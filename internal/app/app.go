// Package app 是组合根: 打开数据库、执行模块迁移并组装所有业务模块。
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/aliveranme/ff-go-backend/internal/module"
	"github.com/aliveranme/ff-go-backend/internal/modules/players"
	"github.com/aliveranme/ff-go-backend/internal/modules/system"
	"github.com/aliveranme/ff-go-backend/internal/platform/config"
	"github.com/aliveranme/ff-go-backend/internal/platform/database"
	"github.com/aliveranme/ff-go-backend/internal/platform/web"
)

// App 持有进程级资源与最终 HTTP handler。
type App struct {
	db      *sql.DB
	handler http.Handler
}

// New 打开 SQLite、执行所有模块的迁移并挂载路由。
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (_ *App, err error) {
	db, err := database.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, closeDB(db))
		}
	}()

	if err = db.PingContext(ctx); err != nil {
		err = fmt.Errorf("app: pinging database: %w", err)
		return nil, err
	}

	// 模块列表就是单体的全部业务边界, 新增模块在这里注册一次。
	modules := []module.Module{
		system.New(db, log),
		players.New(db, log),
	}

	sources := make([]database.Source, 0, len(modules))
	for _, mod := range modules {
		if migrations := mod.Migrations(); migrations != nil {
			sources = append(sources, database.Source{Name: mod.Name(), FS: migrations})
		}
	}
	if err = database.Migrate(ctx, db, sources...); err != nil {
		err = fmt.Errorf("app: migrating database: %w", err)
		return nil, err
	}

	mux := http.NewServeMux()
	for _, mod := range modules {
		mod.Register(mux)
	}

	return &App{db: db, handler: web.NewHandler(log, mux)}, nil
}

// Handler 返回挂好中间件的 HTTP handler。
func (a *App) Handler() http.Handler { return a.handler }

// Close 释放数据库连接。
func (a *App) Close() error { return closeDB(a.db) }

func closeDB(db *sql.DB) error {
	if err := db.Close(); err != nil {
		return fmt.Errorf("app: closing database: %w", err)
	}
	return nil
}
