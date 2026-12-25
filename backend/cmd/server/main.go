// Command server 是后端 HTTP 服务入口。
package main

import (
	"context"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/bootstrap"
)

func main() {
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
		// 启动早期还没有日志器，直接写 stderr。
		_, _ = os.Stderr.WriteString("启动失败: " + err.Error() + "\n")
		os.Exit(1)
	}

	runErr := app.Server.Run(ctx)
	app.Log.Info("HTTP 服务已退出")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	shutErr := app.Shutdown(shutdownCtx)
	if shutErr != nil {
		app.Log.Error("应用关闭出错", "error", shutErr)
	}

	if runErr != nil {
		app.Log.Error("HTTP 服务异常退出", "error", runErr)
		os.Exit(1)
	}
	exitCode := 0
	if runErr != nil || shutErr != nil {
		exitCode = 1
	}
	if err := app.CloseLogger(); err != nil {
		_, _ = os.Stderr.WriteString("关闭日志文件失败: " + err.Error() + "\\n")
		exitCode = 1
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
