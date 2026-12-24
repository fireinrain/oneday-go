package marketdata

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestIntradayCoordinatorPrimarySuccess(t *testing.T) {
	price := 10.1
	calledFallback := false
	c := NewIntradayCoordinator(nil,
		NamedIntradaySource{Name: "tencent", Fetch: func(context.Context, string) (IntradayTrend, error) {
			return IntradayTrend{Date: "20260105", Points: []IntradayPoint{{Time: "0930", Price: &price}}}, nil
		}},
		NamedIntradaySource{Name: "eastmoney", Fetch: func(context.Context, string) (IntradayTrend, error) {
			calledFallback = true
			return IntradayTrend{}, nil
		}},
	)
	res, err := c.Intraday(context.Background(), "600000")
	if err != nil {
		t.Fatal(err)
	}
	if calledFallback {
		t.Fatal("主源成功时不应调用备源")
	}
	if res.Source.Provider != "tencent" || res.Source.FetchedAt.IsZero() ||
		res.Source.DataAt == nil || res.Source.DataAt.Format("20060102") != "20260105" {
		t.Fatalf("meta = %+v", res.Source)
	}
	if len(res.Trend.Points) != 1 {
		t.Fatalf("trend = %+v", res.Trend)
	}
}

func TestIntradayCoordinatorFallbackOnErrorAndEmpty(t *testing.T) {
	price := 10.2
	for _, tc := range []struct {
		name string
		tr   IntradayTrend
		err  error
	}{
		{"error", IntradayTrend{}, errors.New("tx down")},
		{"empty", IntradayTrend{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			c := NewIntradayCoordinator(log,
				NamedIntradaySource{Name: "tencent", Fetch: func(context.Context, string) (IntradayTrend, error) {
					return tc.tr, tc.err
				}},
				NamedIntradaySource{Name: "eastmoney", Fetch: func(context.Context, string) (IntradayTrend, error) {
					return IntradayTrend{Date: "20260105", Points: []IntradayPoint{{Time: "0930", Price: &price}}}, nil
				}},
			)
			res, err := c.Intraday(context.Background(), "600000")
			if err != nil {
				t.Fatal(err)
			}
			if res.Source.Provider != "eastmoney" {
				t.Fatalf("provider = %s", res.Source.Provider)
			}
			logs := buf.String()
			if !strings.Contains(logs, "provider=tencent") ||
				!strings.Contains(logs, "provider=eastmoney") ||
				!strings.Contains(logs, "fallback_used=true") ||
				!strings.Contains(logs, "capability=intraday") {
				t.Fatalf("logs = %s", logs)
			}
			if tc.name == "error" && !strings.Contains(logs, "error_class=error") {
				t.Fatalf("logs = %s", logs)
			}
			if tc.name == "empty" && !strings.Contains(logs, "error_class=empty") {
				t.Fatalf("logs = %s", logs)
			}
		})
	}
}

func TestIntradayCoordinatorInvalidParamDoesNotCallSources(t *testing.T) {
	called := false
	c := NewIntradayCoordinator(nil,
		NamedIntradaySource{Name: "tencent", Fetch: func(context.Context, string) (IntradayTrend, error) {
			called = true
			return IntradayTrend{}, nil
		}},
	)
	if _, err := c.Intraday(context.Background(), "  "); !errors.Is(err, ErrInvalidParam) {
		t.Fatalf("err = %v, want ErrInvalidParam", err)
	}
	if called {
		t.Fatal("参数错误不应调用来源")
	}
}

func TestIntradayCoordinatorAllFail(t *testing.T) {
	txErr := errors.New("tx down")
	c := NewIntradayCoordinator(nil,
		NamedIntradaySource{Name: "tencent", Fetch: func(context.Context, string) (IntradayTrend, error) {
			return IntradayTrend{}, txErr
		}},
		NamedIntradaySource{Name: "eastmoney", Fetch: func(context.Context, string) (IntradayTrend, error) {
			return IntradayTrend{}, nil
		}},
	)
	if _, err := c.Intraday(context.Background(), "600000"); !errors.Is(err, txErr) {
		t.Fatalf("err = %v, want txErr", err)
	}

	c2 := NewIntradayCoordinator(nil,
		NamedIntradaySource{Name: "tencent", Fetch: func(context.Context, string) (IntradayTrend, error) {
			return IntradayTrend{}, nil
		}},
		NamedIntradaySource{Name: "eastmoney", Fetch: func(context.Context, string) (IntradayTrend, error) {
			return IntradayTrend{}, nil
		}},
	)
	if _, err := c2.Intraday(context.Background(), "600000"); !errors.Is(err, ErrNoData) {
		t.Fatalf("err = %v, want ErrNoData", err)
	}
}

func TestIntradayCoordinatorContextTimeout(t *testing.T) {
	c := NewIntradayCoordinator(nil,
		NamedIntradaySource{Name: "tencent", Fetch: func(ctx context.Context, _ string) (IntradayTrend, error) {
			<-ctx.Done()
			return IntradayTrend{}, ctx.Err()
		}},
	)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := c.Intraday(ctx, "600000")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}
