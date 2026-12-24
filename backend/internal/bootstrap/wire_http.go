package bootstrap

import (
	"database/sql"
	"log/slog"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
)

// wireHTTP 构建 Echo 路由器与 HTTP Server。
// Router 只接收已装配好的 RouteMount，不再创建业务 Service、Provider 或 Cron Job。
func wireHTTP(cfg *config.Config, log *slog.Logger, db *sql.DB,
	authSvc *auth.Service, mounts []httptransport.RouteMount) *httptransport.Server {
	router := httptransport.NewRouter(httptransport.RouterDeps{
		Config: cfg,
		Log:    log,
		DB:     db,
		Auth:   authSvc,
		Mounts: mounts,
	})
	return httptransport.NewServer(cfg.Server, router, log)
}
