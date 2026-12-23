package tdx

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// TestGoldenDump 记录或比对适配器的黄金样本（需要真实通达信行情服务器）。
//
//	记录：TDX_INTEGRATION=1 TDX_GOLDEN_OUT=/tmp/tdx_golden.json \
//	      go test ./internal/platform/marketdata/tdx -run TestGoldenDump -v
//
//	比对：TDX_INTEGRATION=1 TDX_GOLDEN_IN=/tmp/tdx_golden.json \
//	      go test ./internal/platform/marketdata/tdx -run TestGoldenDump -v
//
// 适配器对上层承诺的单位（元 / 手 / 元）必须保持不变，因此 v1 与 v2 的
// 样本应当逐值一致。
func TestGoldenDump(t *testing.T) {
	if os.Getenv("TDX_INTEGRATION") != "1" {
		t.Skip("设置 TDX_INTEGRATION=1 运行真实行情测试")
	}
	p := New(os.Getenv("TDX_ADDR"))
	defer func() { _ = p.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	now := time.Now().In(timeutil.CN)
	end := now.Format(timeutil.DateLayout)
	start := now.AddDate(0, 0, -14).Format(timeutil.DateLayout)

	snap := map[string]any{}

	codes, err := p.Codes(ctx, marketdata.ExchangeSH)
	if err != nil {
		t.Fatalf("Codes: %v", err)
	}
	head := codes
	if len(head) > 10 {
		head = head[:10]
	}
	snap["codes_count"] = len(codes)
	snap["codes_head"] = head

	quotes, err := p.Quotes(ctx, "600000", "000001", "300750")
	if err != nil {
		t.Fatalf("Quotes: %v", err)
	}
	qs := make([]map[string]any, 0, len(quotes))
	for _, q := range quotes {
		qs = append(qs, map[string]any{
			"code": q.Code, "last": q.Last, "open": q.Open, "high": q.High,
			"low": q.Low, "close": q.Close, "volume": q.Volume, "amount": q.Amount,
		})
	}
	snap["quotes"] = qs

	daily, err := p.DailyKline(ctx, "600000", 0, 5)
	if err != nil {
		t.Fatalf("DailyKline: %v", err)
	}
	snap["daily"] = normalizeBars(daily)

	rng, err := p.DailyKlineRange(ctx, "600000", start, end)
	if err != nil {
		t.Fatalf("DailyKlineRange: %v", err)
	}
	snap["range"] = normalizeBars(rng)

	idx := map[string]any{"date": nil, "value": nil}
	for i := 1; i <= 14; i++ {
		d := now.AddDate(0, 0, -i).Format(timeutil.DateLayout)
		v, err := p.IndexAmount(ctx, "sh000001", d)
		if err != nil {
			t.Fatalf("IndexAmount: %v", err)
		}
		if v != nil && *v > 0 {
			idx["date"], idx["value"] = d, *v
			break
		}
	}
	snap["index_amount"] = idx

	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	if in := os.Getenv("TDX_GOLDEN_IN"); in != "" {
		want, err := os.ReadFile(in)
		if err != nil {
			t.Fatal(err)
		}
		var wantV any
		if err := json.Unmarshal(want, &wantV); err != nil {
			t.Fatal(err)
		}
		var gotV any
		if err := json.Unmarshal(raw, &gotV); err != nil {
			t.Fatal(err)
		}
		if diffs := goldenDiff("", wantV, gotV, nil); len(diffs) > 0 {
			for _, d := range diffs {
				t.Error(d)
			}
			t.Fatalf("黄金样本不一致（%d 处）", len(diffs))
		}
		t.Log("黄金样本一致")
		return
	}

	out := os.Getenv("TDX_GOLDEN_OUT")
	if out == "" {
		out = "/tmp/tdx_golden.json"
	}
	if err := os.WriteFile(out, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("黄金样本已写入 %s\\n", out)
}

func normalizeBars(bars []marketdata.DailyBar) []map[string]any {
	out := make([]map[string]any, 0, len(bars))
	for _, b := range bars {
		out = append(out, map[string]any{
			"date": b.Time.In(timeutil.CN).Format(timeutil.DateLayout),
			"open": b.Open, "high": b.High, "low": b.Low, "close": b.Close,
			"volume": b.Volume, "amount": b.Amount,
		})
	}
	return out
}

func goldenDiff(path string, want, got any, out []string) []string {
	if len(out) >= 20 {
		return out
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return append(out, path+": 类型不同")
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok {
				out = append(out, path+"."+k+": Go 缺失")
				continue
			}
			out = goldenDiff(path+"."+k, wv, gv, out)
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return append(out, fmt.Sprintf("%s: 长度不同", path))
		}
		for i := range w {
			out = goldenDiff(fmt.Sprintf("%s[%d]", path, i), w[i], g[i], out)
		}
	case float64:
		g, ok := got.(float64)
		if !ok || math.Abs(w-g) > 1e-6 {
			out = append(out, fmt.Sprintf("%s: %v != %v", path, w, got))
		}
	default:
		if fmt.Sprint(want) != fmt.Sprint(got) {
			out = append(out, fmt.Sprintf("%s: %v != %v", path, want, got))
		}
	}
	return out
}
