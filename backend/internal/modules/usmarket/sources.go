// Package usmarket 迁移「美股观察」。
package usmarket

// indices 是展示的指数（代码, 中文名）。
var indices = []indexDef{
	{"DJI", "道琼斯"}, {"IXIC", "纳斯达克"}, {"INX", "标普500"}, {"NDX", "纳指100"},
}

type indexDef struct{ Code, Name string }

// tickers 是静态代表股名单（市值梯度 250 + 中概 30 + 海外热门 32）。
var tickers = []string{
	"AAPL", "MSFT", "NVDA", "GOOG", "AMZN", "SPCX", "META", "TSLA", "AVGO", "LLY",
	"BRK.B", "ANT", "WMT", "JPM", "V", "JNJ", "XOM", "MU", "AMD", "MA",
	"ABBV", "COST", "KO", "CVX", "PG", "PLTR", "CSCO", "HD", "MRK", "BAC",
	"GE", "ORCL", "UNH", "PM", "PANW", "INTC", "RTX", "MS", "AMGN", "TMO",
	"WFC", "CAT", "NFLX", "AMAT", "TXN", "IBM", "GS", "LRCX", "GILD", "DIS",
	"AXP", "CRWD", "MCD", "ANET", "VZ", "PEP", "ABT", "C", "GEV", "WELL",
	"NEE", "TMUS", "DELL", "UNP", "BLK", "APH", "DE", "QCOM", "PFE", "KLAC",
	"CVNA", "SCHW", "TJX", "COP", "DHR", "CRM", "T", "ADI", "ISRG", "BX",
	"VRTX", "PGR", "LMT", "SPGI", "UBER", "LOW", "BA", "MO", "BMY", "MCK",
	"SYK", "ADP", "PLD", "IBKR", "SCCO", "CME", "MRVL", "BKNG", "COF", "DUK",
	"WM", "GD", "FTNT", "EQIX", "WDC", "CSX", "CMCSA", "ADBE", "USB", "SNOW",
	"VLO", "ECL", "MDLZ", "ELV", "TRV", "MCO", "RCL", "WMB", "RSG", "EOG",
	"SNPS", "KMI", "AEP", "SLB", "APD", "CAH", "URI", "FAST", "NDAQ", "MPLX",
	"HOOD", "IDXX", "CMI", "AZO", "OKE", "DAL", "CTVA", "SRE", "HPE", "A",
	"HONA", "F", "FITB", "ED", "MSCI", "VEEV", "AIG", "WEC", "CBRE", "INSM",
	"GEHC", "UI", "VMC", "ZS", "TKO", "UAL", "AEE", "ADM", "CIEN", "KHC",
	"RJF", "MSTR", "TER", "ILMN", "WRB", "NTRS", "CINF", "CPAY", "HPQ", "VICI",
	"ES", "DRI", "ULTA", "CHD", "PPL", "VRSK", "WST", "BRO", "COIN", "CFG",
	"GPN", "WSM", "EIX", "FOX", "MDB", "USFD", "STZ", "FCNCA", "ON", "CMS",
	"JBL", "EFX", "ALNY", "DOW", "RS", "SYF", "ZBH", "CDW", "TSCO", "XPO",
	"TOST", "APG", "ITT", "NRG", "BALL", "BBIO", "WES", "MAS", "EXEL", "CW",
	"CSL", "HAS", "NWS", "GKOS", "OHI", "DOC", "ERIE", "PNFP", "COKE", "ZBRA",
	"BF.A", "REG", "SJM", "FIS", "OWL", "GME", "CLX", "LSCC", "DT", "BMRN",
	"GDDY", "AKAM", "JKHY", "FROG", "PS", "TXRH", "LII", "COO", "MLI", "DAY",
	"AR", "GNRC", "PAYC", "DECK", "PSKY", "PCOR", "DVA", "UHAL", "CUBE", "BWXT",
	"BABA", "PDD", "JD", "BIDU", "NIO", "LI", "XPEV", "NTES", "TCOM", "BILI",
	"FUTU", "TIGR", "ZTO", "YUMC", "BEKE", "MNSO", "TAL", "EDU", "IQ", "WB",
	"HTHT", "QFIN", "LU", "VIPS", "BZ", "EH", "GDS", "VNET", "TME", "ONC",
	"GOOGL", "BRK.A", "PYPL", "TSM", "ASML", "NOW", "DDOG", "ABNB", "NKE", "NET",
	"TEAM", "WDAY", "INTU", "SHOP", "XYZ", "SPOT", "SNAP", "PINS", "ROKU", "DASH",
	"LYFT", "SE", "MRNA", "REGN", "NVO", "AZN", "OXY", "FCX", "NEM", "TGT",
	"EXPE", "WBD",
}
