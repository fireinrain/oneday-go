// Command server 是后端 HTTP 服务入口。
package main

import (
	"context"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"

	"github.com/fireinrain/fight-for-stock/backend/internal/bootstrap"
)

func main() {
	// 可选调试端口：PPROF_ADDR=:6060 时开放 /debug/pprof（默认关闭）。
	if addr := os.Getenv("PPROF_ADDR"); addr != "" {
		go func() {
			_ = http.ListenAndServe(addr, http.DefaultServeMux)
		}()
	}

	app, err := bootstrap.New(context.Background())
	if err != nil {
		// 启动早期还没有日志器，直接写 stderr。
		_, _ = os.Stderr.WriteString("启动失败: " + err.Error() + "\n")
		os.Exit(1)
	}
	defer func() { _ = app.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Server.Run(ctx); err != nil {
		app.Log.Error("HTTP 服务异常退出", "error", err)
		os.Exit(1)
	}
	app.Log.Info("HTTP 服务已退出")
}
