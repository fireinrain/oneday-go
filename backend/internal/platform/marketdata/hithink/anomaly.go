package hithink

import (
	"context"
	"net/url"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// Anomaly 是异动解读条目。时间字段为 Unix 毫秒。
type Anomaly struct {
	AnalysisID       string   `json:"analysis_id"`
	Domain           string   `json:"domain"`
	AnalysisContent  string   `json:"analysis_content"`
	KeyWordList      []string `json:"key_word_list"`
	AnomalyType      string   `json:"anomaly_type"`
	TagCode          string   `json:"tag_code"`
	TagName          string   `json:"tag_name"`
	LinkURL          string   `json:"link_url"`
	CreateTime       int64    `json:"create_time"`
	LastAnomalyTime  int64    `json:"last_anomaly_time"`
	FirstPublishTime int64    `json:"first_publish_time"`
}

// AnomalyAnalysis 查询日期区间的异动解读（日期格式 yyyy-MM-dd）。
// thscode 为空表示全市场；wasTruncated 表示结果被截断。
func (c *Client) AnomalyAnalysis(ctx context.Context, begin, end, thscode string) ([]Anomaly, bool, error) {
	if stockcode.IsExcludedCode(thscode) {
		return []Anomaly{}, false, nil
	}
	params := url.Values{"begin_date": {begin}, "end_date": {end}}
	if thscode != "" {
		params.Set("thscode", thscode)
	}
	var data struct {
		Items        []Anomaly `json:"items"`
		WasTruncated bool      `json:"was_truncated"`
	}
	if err := c.get(ctx, "/api/news/anomaly/analysis", params, &data); err != nil {
		return nil, false, err
	}
	out := make([]Anomaly, 0, len(data.Items))
	for _, it := range data.Items {
		if anomalyExcluded(it) {
			continue
		}
		out = append(out, it)
	}
	return out, data.WasTruncated, nil
}

func anomalyExcluded(it Anomaly) bool {
	if stockcode.ContainsBeijingText(it.AnalysisContent) ||
		stockcode.ContainsBeijingText(it.TagName) ||
		stockcode.ContainsBeijingText(it.LinkURL) {
		return true
	}
	for _, kw := range it.KeyWordList {
		if stockcode.ContainsBeijingText(kw) {
			return true
		}
	}
	return false
}
