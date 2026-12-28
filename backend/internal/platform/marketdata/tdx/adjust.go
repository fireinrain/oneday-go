package tdx

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	tdxgbbq "github.com/injoyai/tdx/v2/lib/gbbq"
	"github.com/injoyai/tdx/v2/protocol"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// defaultGBBQURL 是通达信每日发布的股本变迁文件（含全部除权除息 XRXD 记录）。
// 6MB 左右，一次下载即可覆盖全市场，比逐只股票请求 GetGbbq 更适合每日批量刷新。
const defaultGBBQURL = "https://www.tdx.com.cn/products/data/data/dbf/gbbq.zip"

const maxGBBQArchiveBytes = 64 << 20 // 64MB 上限，防止异常响应占满内存

// AllAdjustEvents 下载并解析全市场 GBBQ 文件，返回全部 XRXD（除权除息）事件。
func (p *Provider) AllAdjustEvents(ctx context.Context) ([]marketdata.AdjustEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	url := p.gbbqURL
	if url == "" {
		url = defaultGBBQURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("tdx: 构造 GBBQ 请求: %w", err)
	}
	client := p.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tdx: 下载 GBBQ: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tdx: 下载 GBBQ 返回 HTTP %d", resp.StatusCode)
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, maxGBBQArchiveBytes+1))
	if err != nil {
		return nil, fmt.Errorf("tdx: 读取 GBBQ 压缩包: %w", err)
	}
	if len(archive) > maxGBBQArchiveBytes {
		return nil, fmt.Errorf("tdx: GBBQ 压缩包超过 %d 字节限制", maxGBBQArchiveBytes)
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("tdx: 解析 GBBQ 压缩包: %w", err)
	}
	var target *zip.File
	for _, f := range zr.File {
		if path.Base(f.Name) == "gbbq" {
			target = f
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("tdx: GBBQ 压缩包缺少 gbbq 文件")
	}
	rc, err := target.Open()
	if err != nil {
		return nil, fmt.Errorf("tdx: 打开 GBBQ 数据文件: %w", err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxGBBQArchiveBytes+1))
	if err != nil {
		return nil, fmt.Errorf("tdx: 读取 GBBQ 数据文件: %w", err)
	}
	if len(raw) > maxGBBQArchiveBytes {
		return nil, fmt.Errorf("tdx: GBBQ 数据文件超过 %d 字节限制", maxGBBQArchiveBytes)
	}
	rows, err := tdxgbbq.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("tdx: 解码 GBBQ: %w", err)
	}
	return eventsFromLibGBBQ(rows), nil
}

// AdjustEvents 通过通达信行情连接读取单只股票的全部 XRXD（除权除息）事件。
// 用于日更尚未执行时的按需兜底；全市场每日刷新走 AllAdjustEvents。
func (p *Provider) AdjustEvents(ctx context.Context, code string) ([]marketdata.AdjustEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stockcode.IsExcludedCode(code) {
		return nil, fmt.Errorf("已按规则排除北交所/北证/新三板股票")
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	gc, ok := c.(interface {
		GetGbbq(code string) (*protocol.GbbqResp, error)
	})
	if !ok {
		return nil, fmt.Errorf("tdx: 当前连接不支持 GBBQ 查询")
	}
	resp, err := gc.GetGbbq(code)
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取 GBBQ(%s): %w", code, err)
	}
	if resp == nil {
		return nil, nil
	}
	return eventsFromProtocolGBBQ(resp.List), nil
}

func eventsFromLibGBBQ(rows tdxgbbq.GBBQs) []marketdata.AdjustEvent {
	out := make([]marketdata.AdjustEvent, 0, len(rows)/3)
	for _, r := range rows {
		if r == nil || r.Category != 1 {
			continue
		}
		out = appendAdjustEvent(out, r.Code, r.Date.Format("20060102"), r.C1, r.C2, r.C3, r.C4)
	}
	return out
}

func eventsFromProtocolGBBQ(rows []*protocol.Gbbq) []marketdata.AdjustEvent {
	out := make([]marketdata.AdjustEvent, 0, len(rows)/3)
	for _, r := range rows {
		if r == nil || r.Category != 1 {
			continue
		}
		out = appendAdjustEvent(out, r.Code, r.Time.Format("20060102"), r.C1, r.C2, r.C3, r.C4)
	}
	return out
}

func appendAdjustEvent(out []marketdata.AdjustEvent, code, date string,
	fenhong, peigujia, songzhuangu, peigu float64) []marketdata.AdjustEvent {
	code = plainCode(code)
	if code == "" || date == "" || stockcode.IsExcludedCode(code) {
		return out
	}
	if fenhong == 0 && peigujia == 0 && songzhuangu == 0 && peigu == 0 {
		return out // 无实际除权内容的事件不落库
	}
	return append(out, marketdata.AdjustEvent{
		Code: code, Date: date,
		Fenhong: fenhong, Peigujia: peigujia, Songzhuangu: songzhuangu, Peigu: peigu,
	})
}

// plainCode 把 "sh.603596" / "sh603596" / "603596" 统一为 6 位数字代码。
func plainCode(code string) string {
	code = strings.TrimSpace(code)
	if i := strings.LastIndexAny(code, ".:"); i >= 0 {
		code = code[i+1:]
	}
	code = strings.TrimLeft(code, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if len(code) != 6 {
		return ""
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return code
}
