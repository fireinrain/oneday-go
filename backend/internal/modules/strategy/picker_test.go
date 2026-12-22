package strategy

import (
	"testing"

	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

func TestDedupSignals(t *testing.T) {
	sigs := []sbase.Signal{
		{Code: "A", Mode: "m1", Score: 80},
		{Code: "A", Mode: "m1", Score: 90},
		{Code: "A", Mode: "m2", Score: 70},
		{Code: "B", Mode: "m1", Score: 60},
	}
	got := dedupSignals(sigs, 2)
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	if got[0].Code != "A" || got[0].Mode != "m1" || got[0].Score != 90 {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].Mode != "m2" {
		t.Fatalf("got[1] = %+v", got[1])
	}

	all := dedupSignals(sigs, 0)
	if len(all) != 3 {
		t.Fatalf("all = %d, want 3（同股同模式去重）", len(all))
	}
}

func TestEmptyReasonOf(t *testing.T) {
	if got := EmptyReasonOf("long-kong-long", "退潮", nil); got != "退潮/冰点：龙空龙纪律——强制空仓，不参与跟风与抄底。" {
		t.Errorf("long-kong-long = %s", got)
	}
	if got := EmptyReasonOf("ma-break", "退潮", nil); got != "退潮/冰点：该策略在当前环境无合格买点，建议降低仓位或空仓。" {
		t.Errorf("退潮 = %s", got)
	}
	avoid := []sbase.Signal{{Mode: "高位连板·回调(回避)"}, {Mode: "破位·回避"}}
	if got := EmptyReasonOf("ma-break", "震荡", avoid); got != "当日仅有『回避』类信号，无买点，建议空仓观察。" {
		t.Errorf("avoid = %s", got)
	}
	ok := []sbase.Signal{{Mode: "首板·缩量回调"}}
	if got := EmptyReasonOf("ma-break", "震荡", ok); got != "该交易日无符合所选策略的标的。" {
		t.Errorf("default = %s", got)
	}
}
