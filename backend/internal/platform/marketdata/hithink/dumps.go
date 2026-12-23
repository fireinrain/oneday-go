package hithink

import "context"

// MarketDumpURL 是市场数据转储文件的预签名下载地址（有效期约 5 分钟）。
type MarketDumpURL struct {
	PresignedURL          string `json:"presigned_url"`
	PresignedURLExpiresAt string `json:"presigned_url_expires_at"`
}

func (c *Client) marketDumpURL(ctx context.Context, path string) (*MarketDumpURL, error) {
	var data MarketDumpURL
	if err := c.get(ctx, path, nil, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// MarketDumpDailyKURL 返回全 A 股最近约 10 年日 K（未复权 Parquet）的下载地址。
func (c *Client) MarketDumpDailyKURL(ctx context.Context) (*MarketDumpURL, error) {
	return c.marketDumpURL(ctx, "/api/dump/market-dumps/daily-k/download-url")
}

// MarketDumpDailyK10DURL 返回全市场最近 10 个交易日日 K 的下载地址。
func (c *Client) MarketDumpDailyK10DURL(ctx context.Context) (*MarketDumpURL, error) {
	return c.marketDumpURL(ctx, "/api/dump/market-dumps/daily-k-10d/download-url")
}

// MarketDumpAdjustmentFactorsURL 返回全市场复权事件（分红/送股/配股）的下载地址。
func (c *Client) MarketDumpAdjustmentFactorsURL(ctx context.Context) (*MarketDumpURL, error) {
	return c.marketDumpURL(ctx, "/api/dump/market-dumps/adjustment-factors/download-url")
}
