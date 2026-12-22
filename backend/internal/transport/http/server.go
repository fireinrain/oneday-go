// Package http 负责构建 HTTP 服务与路由（Echo v5 接入层）。
package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/config"
)

// Server 封装 Echo 实例与标准库 http.Server 的生命周期。
type Server struct {
	echo            *echo.Echo
	http            *nethttp.Server
	log             *slog.Logger
	shutdownTimeout time.Duration
}

// NewServer 创建 HTTP 服务。
func NewServer(cfg config.ServerConfig, e *echo.Echo, log *slog.Logger) *Server {
	addr := cfg.Addr
	if addr == "" {
		addr = ":8080"
	}
	srv := &nethttp.Server{
		Addr:           addr,
		Handler:        e,
		ReadTimeout:    time.Duration(cfg.ReadTimeoutSec) * time.Second,
		WriteTimeout:   time.Duration(cfg.WriteTimeoutSec) * time.Second,
		IdleTimeout:    time.Duration(cfg.IdleTimeoutSec) * time.Second,
		MaxHeaderBytes: cfg.MaxHeaderBytes,
	}
	shutdown := time.Duration(cfg.ShutdownSec) * time.Second
	if shutdown <= 0 {
		shutdown = 10 * time.Second
	}
	return &Server{echo: e, http: srv, log: log, shutdownTimeout: shutdown}
}

// Run 启动服务并阻塞，直到 ctx 取消或监听失败。
// ctx 取消时执行优雅关闭：停止接收新请求，等待在途请求完成。
func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("HTTP 服务启动", "addr", s.http.Addr)
		if err := s.http.ListenAndServe(); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		s.log.Info("HTTP 服务关闭中", "timeout", s.shutdownTimeout.String())
		shutCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
		defer cancel()
		return s.http.Shutdown(shutCtx)
	}
}
