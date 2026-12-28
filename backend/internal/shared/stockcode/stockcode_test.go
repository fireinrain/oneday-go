package stockcode

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"600000":     "600000",
		" 600000 ":   "600000",
		"600000.SH":  "600000",
		"000001.sz":  "000001",
		"BJ830799":   "830799",
		"830799.BJ":  "830799",
		"920001":     "920001",
		"sh688001":   "688001",
		"abc":        "",
		"60000":      "",
		"6000000":    "",
		"600000.SZ ": "600000",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsBeijing(t *testing.T) {
	beijing := []string{
		"430047", "830799", "831010", "870436", "889001", "920001",
		"830799.BJ", "920001.BJ", "BJ830799", "BSE830799", "830799.bse",
	}
	for _, c := range beijing {
		if !IsBeijing(c) {
			t.Errorf("IsBeijing(%q) = false, want true", c)
		}
		if !IsExcludedCode(c) {
			t.Errorf("IsExcludedCode(%q) = false, want true", c)
		}
	}
	allowed := []string{
		"600000", "601318", "603000", "605001", "000001", "001979",
		"002594", "003816", "300750", "301236", "688981", "689009",
		"510300", "159915", "512100", "600000.SH", "000001.SZ",
	}
	for _, c := range allowed {
		if IsBeijing(c) {
			t.Errorf("IsBeijing(%q) = true, want false", c)
		}
		if IsExcludedCode(c) {
			t.Errorf("IsExcludedCode(%q) = true, want false", c)
		}
	}
}

func TestContainsBeijingText(t *testing.T) {
	yes := []string{
		"北交所股票", "选北证50成分股", "新三板精选层", "北京证券交易所",
		"bse listed", "北证A股，今日涨停",
	}
	for _, s := range yes {
		if !ContainsBeijingText(s) {
			t.Errorf("ContainsBeijingText(%q) = false, want true", s)
		}
	}
	no := []string{
		"沪深A股，今日涨停", "南北交流", "创业板+科创板", "业绩预告",
	}
	for _, s := range no {
		if ContainsBeijingText(s) {
			t.Errorf("ContainsBeijingText(%q) = true, want false", s)
		}
	}
}

func TestSQLNotExcluded(t *testing.T) {
	got := SQLNotExcluded("a.code")
	want := "NOT (a.code LIKE '4%' OR a.code LIKE '8%' OR a.code LIKE '92%' OR a.code LIKE '%.BJ')"
	if got != want {
		t.Fatalf("SQLNotExcluded = %q", got)
	}
	if SQLNotExcluded("code; DROP TABLE x") != "1=0" {
		t.Fatalf("unsafe column should be rejected")
	}
}
