package hithink

import (
	"context"
	"net/url"
)

// FinancialIndicator 是单个财务指标；Value 保留原始数值字符串（缺失为 nil）。
type FinancialIndicator struct {
	IndexID string  `json:"index_id"`
	Value   *string `json:"value"`
}

// AbilityBlock 是一类能力（growth/profitability/solvency/operation/cash-flow）下的指标。
type AbilityBlock struct {
	Ability    string               `json:"ability"`
	Indicators []FinancialIndicator `json:"indicators"`
}

// FinancialReport 是某报告期的财务指标结果。
type FinancialReport struct {
	THSCode   string         `json:"thscode"`
	Report    string         `json:"report"`
	Abilities []AbilityBlock `json:"abilities"`
}

// FinancialIndicators 查询单只 A 股指定报告期的财务指标。
// report 形如 2025-1（1 一季报 / 2 中报 / 3 三季报 / 4 年报）。
func (c *Client) FinancialIndicators(ctx context.Context, thscode, report string) (*FinancialReport, error) {
	params := url.Values{"thscode": {thscode}, "report": {report}}
	var data FinancialReport
	if err := c.get(ctx, "/api/a-share/financials/indicators", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
