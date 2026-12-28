package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// WatchlistAlerts 是提醒阈值；nil 表示不修改该列。
type WatchlistAlerts struct {
	PctUp     *float64
	PctDown   *float64
	Price     *float64
	PriceDown *float64
	MA        *int
	MADir     *string
}

// ImportStock 是导入的一只证券。
type ImportStock struct {
	Code string
	Name string
}

// ImportGroup 是导入的一个分组。
type ImportGroup struct {
	Name   string
	Stocks []ImportStock
}

// ImportResult 是批量导入的统计结果。
type ImportResult struct {
	Imported      int              `json:"imported"`
	Skipped       int              `json:"skipped"`
	GroupsCreated int              `json:"groups_created"`
	GroupsReused  int              `json:"groups_reused"`
	Invalid       []map[string]any `json:"invalid"`
}

// ImportWatchlist 在一个事务里批量导入自选与分组。
//
//   - code 必须为 6 位数字，非法行收集到 invalid 而不中断整批；
//   - 已存在的票/同名分组复用（幂等）；
//   - sort_order 全部由服务端分配；
//   - prices 提供 add_price（由上层行情获得）。
func (s *Store) ImportWatchlist(ctx context.Context, groups []ImportGroup, rows []ImportStock,
	targetGroupID *int64, prices map[string]*float64) (ImportResult, error) {
	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	res := ImportResult{Invalid: []map[string]any{}}

	order := make([]string, 0)
	names := make(map[string]string)
	take := func(code, name string) (string, bool) {
		code, name = strings.TrimSpace(code), strings.TrimSpace(name)
		if len(code) != 6 || !allDigits(code) {
			res.Invalid = append(res.Invalid, map[string]any{"code": code, "reason": "代码须为 6 位数字"})
			return "", false
		}
		if stockcode.IsExcludedCode(code) {
			res.Invalid = append(res.Invalid, map[string]any{"code": code, "reason": "已按规则排除北交所/北证/新三板股票"})
			return "", false
		}
		if _, ok := names[code]; !ok {
			names[code] = name
			order = append(order, code)
		} else if name != "" && names[code] == "" {
			names[code] = name
		}
		return code, true
	}

	normGroups := make([]struct {
		Name  string
		Codes []string
	}, 0, len(groups))
	for _, g := range groups {
		gname := strings.TrimSpace(g.Name)
		if gname == "" {
			continue
		}
		codes := make([]string, 0, len(g.Stocks))
		for _, st := range g.Stocks {
			if code, ok := take(st.Code, st.Name); ok {
				codes = append(codes, code)
			}
		}
		normGroups = append(normGroups, struct {
			Name  string
			Codes []string
		}{gname, codes})
	}
	rowCodes := make([]string, 0, len(rows))
	for _, st := range rows {
		if code, ok := take(st.Code, st.Name); ok {
			rowCodes = append(rowCodes, code)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer rollbackTx(tx)

	codeIDs := make(map[string]int64, len(order))
	for i := 0; i < len(order); i += 400 {
		chunk := order[i:minInt(i+400, len(order))]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, c := range chunk {
			args = append(args, c)
		}
		dbRows, err := tx.QueryContext(ctx,
			`SELECT code, id FROM watchlist WHERE code IN (`+placeholders+`)`, args...)
		if err != nil {
			return res, err
		}
		for dbRows.Next() {
			var code string
			var id int64
			if err := dbRows.Scan(&code, &id); err != nil {
				dbRows.Close()
				return res, err
			}
			codeIDs[code] = id
		}
		if err := dbRows.Err(); err != nil {
			dbRows.Close()
			return res, err
		}
		dbRows.Close()
	}

	var maxOrder int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist`).Scan(&maxOrder); err != nil {
		return res, err
	}
	newCodes := make([]string, 0)
	for _, code := range order {
		if _, ok := codeIDs[code]; !ok {
			newCodes = append(newCodes, code)
		}
	}
	for i, code := range newCodes {
		var ap *float64
		if prices != nil {
			ap = prices[code]
		}
		id, err := s.insertID(ctx, tx,
			`INSERT INTO watchlist(code, name, kind, sort_order, add_price, created_at, updated_at)
			 VALUES(?, ?, 'stock', ?, ?, ?, ?)`,
			code, names[code], maxOrder+i+1, ap, now, now)
		if err != nil {
			return res, err
		}
		codeIDs[code] = id
	}
	res.Imported = len(newCodes)

	groupIDs := make(map[string]int64)
	gRows, err := tx.QueryContext(ctx, `SELECT id, name FROM watchlist_group`)
	if err != nil {
		return res, err
	}
	for gRows.Next() {
		var (
			id   int64
			name string
		)
		if err := gRows.Scan(&id, &name); err != nil {
			gRows.Close()
			return res, err
		}
		groupIDs[name] = id
	}
	if err := gRows.Err(); err != nil {
		gRows.Close()
		return res, err
	}
	gRows.Close()

	var gmax int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist_group`).Scan(&gmax); err != nil {
		return res, err
	}

	linkGroup := func(gid int64, codes []string) error {
		var cur int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist_group_item WHERE group_id = ?`,
			gid).Scan(&cur); err != nil {
			return err
		}
		for _, code := range codes {
			wid := codeIDs[code]
			if wid == 0 {
				continue
			}
			var exists int64
			err := tx.QueryRowContext(ctx,
				`SELECT id FROM watchlist_group_item WHERE group_id = ? AND watchlist_id = ?`,
				gid, wid).Scan(&exists)
			if err == nil {
				continue
			}
			if !isNotFound(err) {
				return err
			}
			cur++
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO watchlist_group_item(group_id, watchlist_id, sort_order, created_at)
				 VALUES(?, ?, ?, ?)`, gid, wid, cur, now); err != nil {
				return err
			}
		}
		return nil
	}

	for _, g := range normGroups {
		gid, ok := groupIDs[g.Name]
		if ok {
			res.GroupsReused++
		} else {
			gmax++
			gid, err = s.insertID(ctx, tx,
				`INSERT INTO watchlist_group(name, sort_order, created_at, updated_at) VALUES(?, ?, ?, ?)`,
				g.Name, gmax, now, now)
			if err != nil {
				return res, err
			}
			groupIDs[g.Name] = gid
			res.GroupsCreated++
		}
		if err := linkGroup(gid, g.Codes); err != nil {
			return res, err
		}
	}

	if targetGroupID != nil && *targetGroupID > 0 && len(rowCodes) > 0 {
		if err := linkGroup(*targetGroupID, rowCodes); err != nil {
			return res, err
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Skipped = len(res.Invalid)
	return res, nil
}

// ListWatchlist 返回全部自选（按 sort_order, id）。
func (s *Store) ListWatchlist(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM watchlist WHERE `+notExcludedSQL("code")+` ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(list, "code"), nil
}

// AddWatchlist 添加自选；已存在则返回原 id（幂等）。
// addPrice 由调用方通过行情获得，store 不访问网络。
func (s *Store) AddWatchlist(ctx context.Context, code, name, kind string, addPrice *float64) (int64, error) {
	if stockcode.IsExcludedCode(code) {
		return 0, fmt.Errorf("已按规则排除北交所/北证/新三板股票")
	}
	var existing int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM watchlist WHERE code = ?`, code).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if !isNotFound(err) {
		return 0, err
	}

	var maxOrder int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist`).Scan(&maxOrder); err != nil {
		return 0, err
	}
	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	return s.insertID(ctx, s.db,
		`INSERT INTO watchlist(code, name, kind, sort_order, add_price, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?)`,
		code, name, kind, maxOrder+1, addPrice, now, now)
}

// RemoveWatchlist 删除单条自选。
func (s *Store) RemoveWatchlist(ctx context.Context, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM watchlist WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RemoveWatchlistMany 在同一事务里删除自选及其分组关联，返回删除的自选数。
func (s *Store) RemoveWatchlistMany(ctx context.Context, ids []int64) (int, error) {
	clean := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return 0, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(clean)), ",")
	args := make([]any, 0, len(clean)*2)
	for _, id := range clean {
		args = append(args, id)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM watchlist_group_item WHERE watchlist_id IN (`+placeholders+`)`, args...); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM watchlist WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

// SetWatchlistAlerts 更新提醒阈值（alert_ma_dir 为空时写 both）。
func (s *Store) SetWatchlistAlerts(ctx context.Context, id int64, a WatchlistAlerts) error {
	dir := "both"
	if a.MADir != nil {
		dir = *a.MADir
	}
	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	_, err := s.db.ExecContext(ctx,
		`UPDATE watchlist SET alert_pct_up=?, alert_pct_down=?, alert_price=?,
		 alert_price_down=?, alert_ma=?, alert_ma_dir=?, updated_at=? WHERE id=?`,
		a.PctUp, a.PctDown, a.Price, a.PriceDown, a.MA, dir, now, id)
	return err
}

// ListWatchlistGroups 返回全部分组（按 sort_order, id），每个分组带 items。
func (s *Store) ListWatchlistGroups(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM watchlist_group ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups, err := scanRows(rows)
	if err != nil {
		return nil, err
	}

	itemRows, err := s.db.QueryContext(ctx, `
		SELECT gi.group_id, gi.watchlist_id, gi.sort_order,
		       w.code, w.name, w.kind, w.sort_order AS wl_sort_order
		FROM watchlist_group_item gi
		JOIN watchlist w ON w.id = gi.watchlist_id
		WHERE `+notExcludedSQL("w.code")+`
		ORDER BY gi.group_id, gi.sort_order, gi.id`)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()
	items, err := scanRows(itemRows)
	if err != nil {
		return nil, err
	}
	items = filterExcludedStockRows(items, "code")

	byGroup := make(map[int64][]map[string]any)
	for _, it := range items {
		gid := int64(asInt64(it["group_id"]))
		byGroup[gid] = append(byGroup[gid], it)
	}
	for _, g := range groups {
		gid := int64(asInt64(g["id"]))
		list := byGroup[gid]
		if list == nil {
			list = []map[string]any{}
		}
		g["items"] = list
	}
	return groups, nil
}

// CreateWatchlistGroup 创建分组并返回 id。名称为空返回错误。
func (s *Store) CreateWatchlistGroup(ctx context.Context, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("分组名称不能为空")
	}
	var maxOrder int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist_group`).Scan(&maxOrder); err != nil {
		return 0, err
	}
	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	return s.insertID(ctx, s.db,
		`INSERT INTO watchlist_group(name, sort_order, created_at, updated_at) VALUES(?, ?, ?, ?)`,
		name, maxOrder+1, now, now)
}

// UpdateWatchlistGroup 更新名称/排序；无字段返回 (false, nil)。
func (s *Store) UpdateWatchlistGroup(ctx context.Context, id int64, name *string, sortOrder *int) (bool, error) {
	sets := make([]string, 0, 3)
	args := make([]any, 0, 4)
	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" {
			return false, fmt.Errorf("分组名称不能为空")
		}
		sets = append(sets, "name = ?")
		args = append(args, n)
	}
	if sortOrder != nil {
		sets = append(sets, "sort_order = ?")
		args = append(args, *sortOrder)
	}
	if len(sets) == 0 {
		return false, nil
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout), id)

	res, err := s.db.ExecContext(ctx,
		`UPDATE watchlist_group SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteWatchlistGroup 删除分组及其关联。
func (s *Store) DeleteWatchlistGroup(ctx context.Context, id int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollbackTx(tx)

	if _, err := tx.ExecContext(ctx, `DELETE FROM watchlist_group_item WHERE group_id = ?`, id); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM watchlist_group WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

// AddToWatchlistGroup 把自选加入分组；已存在返回 true。
func (s *Store) AddToWatchlistGroup(ctx context.Context, groupID, watchlistID int64) (bool, error) {
	var existing int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM watchlist_group_item WHERE group_id = ? AND watchlist_id = ?`,
		groupID, watchlistID).Scan(&existing)
	if err == nil {
		return true, nil
	}
	if !isNotFound(err) {
		return false, err
	}
	var maxOrder int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) FROM watchlist_group_item WHERE group_id = ?`,
		groupID).Scan(&maxOrder); err != nil {
		return false, err
	}
	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO watchlist_group_item(group_id, watchlist_id, sort_order, created_at) VALUES(?, ?, ?, ?)`,
		groupID, watchlistID, maxOrder+1, now)
	return err == nil, err
}

// RemoveFromWatchlistGroup 从分组移除自选。
func (s *Store) RemoveFromWatchlistGroup(ctx context.Context, groupID, watchlistID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM watchlist_group_item WHERE group_id = ? AND watchlist_id = ?`, groupID, watchlistID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RecentCloses 返回某票最近 n 根有效收盘价（日期升序）。
func (s *Store) RecentCloses(ctx context.Context, code string, n int) ([]float64, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT close FROM daily_kline WHERE code = ? AND close IS NOT NULL
		 ORDER BY date DESC LIMIT ?`, code, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]float64, 0, n)
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	// 反转为日期升序。
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// KlineRecentMAPct 一次取回最近收盘，计算 MA 与区间涨幅。
// 返回 (ma: maN → float|null, pct: pctN → float|null)。
func (s *Store) KlineRecentMAPct(ctx context.Context, code string, periods, days []int) (map[string]any, map[string]any, error) {
	maxPeriod, maxDays := 0, 0
	for _, n := range periods {
		if n > maxPeriod {
			maxPeriod = n
		}
	}
	for _, n := range days {
		if n > maxDays {
			maxDays = n
		}
	}
	need := maxPeriod
	if maxDays+1 > need {
		need = maxDays + 1
	}
	if need <= 0 {
		ma, pct := maPctOfCloses(nil, periods, days)
		return ma, pct, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, close FROM daily_kline WHERE code = ? AND close IS NOT NULL
		 ORDER BY date DESC LIMIT ?`, code, need)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	dates := make([]string, 0, need)
	closes := make([]float64, 0, need)
	for rows.Next() {
		var d string
		var c float64
		if err := rows.Scan(&d, &c); err != nil {
			return nil, nil, err
		}
		dates = append(dates, d)
		closes = append(closes, c)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// 反转为日期升序。
	for i, j := 0, len(dates)-1; i < j; i, j = i+1, j-1 {
		dates[i], dates[j] = dates[j], dates[i]
		closes[i], closes[j] = closes[j], closes[i]
	}
	if len(dates) > 0 {
		events, err := s.AdjustEvents(ctx, code)
		if err != nil {
			return nil, nil, err
		}
		anchor := dates[len(dates)-1]
		for i := range closes {
			closes[i] = klineadjust.QFQ(closes[i], dates[i], events, anchor)
		}
	}
	ma, pct := maPctOfCloses(closes, periods, days)
	return ma, pct, nil
}

// maPctOfCloses 由最近收盘序列计算 MA 与区间涨幅。
func maPctOfCloses(closes []float64, periods, days []int) (map[string]any, map[string]any) {
	ma := make(map[string]any, len(periods))
	for _, n := range periods {
		if len(closes) >= n {
			sum := 0.0
			for _, v := range closes[len(closes)-n:] {
				sum += v
			}
			ma[fmt.Sprintf("ma%d", n)] = numutil.Round(sum/float64(n), 3)
		} else {
			ma[fmt.Sprintf("ma%d", n)] = nil
		}
	}
	pct := make(map[string]any, len(days))
	var last *float64
	if len(closes) > 0 {
		last = &closes[len(closes)-1]
	}
	for _, n := range days {
		if last != nil && len(closes) > n {
			prev := closes[len(closes)-1-n]
			if prev != 0 {
				pct[fmt.Sprintf("pct_%d", n)] = numutil.Round((*last-prev)/prev*100, 2)
			} else {
				pct[fmt.Sprintf("pct_%d", n)] = nil
			}
		} else {
			pct[fmt.Sprintf("pct_%d", n)] = nil
		}
	}
	return ma, pct
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case string:
		var n int64
		if _, err := fmt.Sscan(x, &n); err != nil {
			return 0 // 非数字字符串按 0 处理（展示字段，容错优先）
		}
		return n
	default:
		return 0
	}
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
