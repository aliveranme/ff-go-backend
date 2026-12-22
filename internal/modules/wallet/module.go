package wallet

import (
	"database/sql"
	"embed"
	"io/fs"
	"net/http"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 是钱包模块：只提供账本服务，没有独立的客户端 HTTP 契约。
type Module struct {
	ledger *Ledger
}

// New 构造钱包模块。
func New(db *sql.DB) *Module {
	return &Module{ledger: NewLedger(db)}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "wallet" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("wallet: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 实现 module.Module；账本由业务模块调用，不注册路由。
func (m *Module) Register(*http.ServeMux) {}

// Ledger 返回账本服务。
func (m *Module) Ledger() *Ledger { return m.ledger }
