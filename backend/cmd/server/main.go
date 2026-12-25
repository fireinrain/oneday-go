// Command server 是后端 HTTP 服务入口。
package main

import (
	"context"
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/bootstrap"
)

func main() {
	os.Exit(run())
}

func run() (exitCode int) {
	// 可选调试端口：PPROF_ADDR=:6060 时开放 /debug/pprof（默认关闭）。
	if addr := os.Getenv("PPROF_ADDR"); addr != "" {
		go func() {
			_ = http.ListenAndServe(addr, http.DefaultServeMux)
		}()
	}

	// 收到中断信号时取消应用级 Context：停止 HTTP 接收、取消调度与后台任务。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := bootstrap.New(ctx)
	if err != nil {
		// 日志初始化失败或启动早期失败时，直接写 stderr。
		_, _ = fmt.Fprintln(os.Stderr, "启动失败:", err)
		return 1
	}
	// run 返回后才执行 os.Exit，因此这里的 defer 能确保日志文件被关闭。
	defer func() {
		if err := app.CloseLogger(); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "关闭日志文件失败:", err)
			exitCode = 1
		}
	}()

	runErr := app.Server.Run(ctx)
	app.Log.Info("HTTP 服务已退出")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	shutErr := app.Shutdown(shutdownCtx)
	cancel()

	if runErr != nil {
		app.Log.Error("HTTP 服务异常退出", "error", runErr)
	}
	if shutErr != nil {
		app.Log.Error("应用关闭出错", "error", shutErr)
	}
	if runErr != nil || shutErr != nil {
		return 1
	}
	return 0
}
