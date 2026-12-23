package sina

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const defaultCalendarURL = "https://finance.sina.com.cn/realstock/company/klc_td_sh.txt"

// TradeCalendar 抓取并解码新浪交易日历（升序 YYYYMMDD）。
//
// 新浪返回 `var datelist="<编码串>";`，编码串由一段混淆 JS 解码。
// 这里移植了解码器中本数据实际使用的「格式 139」分支，
// 并用原 JS 的输出现场比对（见 calendar_test.go）。
func (s *Source) TradeCalendar(ctx context.Context) ([]string, error) {
	u := s.calendarURL
	if u == "" {
		u = defaultCalendarURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("sina calendar HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	text := string(body)
	eq := strings.Index(text, "=")
	if eq < 0 {
		return nil, fmt.Errorf("sina calendar: 缺少赋值")
	}
	rest := text[eq+1:]
	if semi := strings.Index(rest, ";"); semi >= 0 {
		rest = rest[:semi]
	}
	payload := strings.ReplaceAll(rest, `"`, "")

	dates, err := DecodeKLCDates(payload)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(dates)+1)
	for _, d := range dates {
		set[d] = true
	}
	// 与原实现一致：新浪日历缺 1992-05-04，但那天是交易日。
	set["19920504"] = true
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// bitReader 读取 Base64 字符展开后的位流（每字符 6 位，低位在前）。
type bitReader struct {
	sym []int
	pos int
	off int
	n   int
}

func (b *bitReader) bit() bool {
	if b.pos >= b.n {
		return false
	}
	v := b.sym[b.pos]&(1<<b.off) != 0
	b.off++
	if b.off >= 6 {
		b.off -= 6
		b.pos++
	}
	return v
}

// readN 变长整数：符号位 + 连续 1 的个数。
func (b *bitReader) readN() int {
	t := b.bit()
	e := 1
	for {
		if !b.bit() {
			if t {
				return e
			}
			return -e
		}
		e++
	}
}

// read 按长度列表读取字段（移植自 JS 的 w）。
// signed 为补码标记；多段（>30 位）合并为单个整数。
func (b *bitReader) read(lengths []int, signed []bool) []int {
	out := make([]int, len(lengths))
	for s, length := range lengths {
		c := length
		n := 0
		if c != 0 {
			if b.pos >= b.n {
				return out
			}
			if c <= 30 {
				for {
					h := 6 - b.off
					if c < h {
						h = c
					}
					n |= ((b.sym[b.pos] >> b.off) & ((1 << h) - 1)) << (length - c)
					b.off += h
					if b.off >= 6 {
						b.off -= 6
						b.pos++
					}
					c -= h
					if c <= 0 {
						break
					}
				}
				if signedAt(signed, s) && n >= (1<<(length-1)) {
					n -= 1 << length
				}
			} else {
				hi := b.read([]int{30}, nil)[0]
				lo := b.read([]int{length - 30}, []bool{signedAt(signed, s)})[0]
				n = hi + (lo << 30)
			}
		}
		out[s] = n
	}
	return out
}

func signedAt(signed []bool, i int) bool {
	return i < len(signed) && signed[i]
}

// DecodeKLCDates 解码 klc_td_sh 的日期列表（格式 139）。
func DecodeKLCDates(payload string) ([]string, error) {
	table := symbolTable()
	sym := make([]int, len(payload))
	for i, ch := range payload {
		idx := strings.IndexRune(table, ch)
		if idx < 0 {
			return nil, fmt.Errorf("sina calendar: 非法字符 %q", ch)
		}
		sym[i] = idx
	}
	b := &bitReader{sym: sym, n: len(sym)}

	head := b.read([]int{12, 6}, nil)
	// 第二段的高 6 位异或 63 是版本号；日历数据为 0。
	if s := 63 ^ head[1]; s > 1 {
		return []string{}, nil
	}

	rl := 0
	day := b.read([]int{18}, nil)[0] - 1
	end := b.read([]int{18}, nil)[0]

	var out []string
	n := -1
	for day < end {
		day++
		if m := day % 7; m == 3 || m == 4 {
			day += 5 - m // 跳过周末
		}
		date := dayToDate(day)

		if n <= 0 {
			if b.bit() {
				rl += b.readN()
			}
			n = b.read([]int{3 * rl}, []bool{false})[0] + 1
			if out == nil {
				out = []string{date}
				n--
			}
		} else {
			out = append(out, date)
		}
		n--
	}
	return out, nil
}

// dayToDate 把「自 1970-01-01 起的天数 + 7657」转换为 YYYYMMDD。
func dayToDate(day int) string {
	return time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, 7657+day).Format("20060102")
}

func symbolTable() string {
	var arr [64]byte
	for l := 0; l < 64; l++ {
		if l < 26 {
			arr[l] = byte('A' + l)
			arr[l+26] = byte('a' + l)
			if l < 10 {
				arr[l+52] = byte('0' + l)
			}
		}
	}
	arr[62], arr[63] = '+', '/'
	return string(arr[:])
}
