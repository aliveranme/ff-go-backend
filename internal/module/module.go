// Package module 定义模块化单体中每个业务模块必须实现的契约。
//
// 一个模块是一个纵切片: 自带 HTTP 路由, 并可自带 SQL 迁移。
// 模块之间不直接导入对方, 跨模块协作通过 app 组合根注入的接口完成。
package module

import (
	"io/fs"
	"net/http"
)

// Module 是模块化单体中的一个业务模块。
type Module interface {
	// Name 用于给迁移版本加前缀, 必须全局唯一且稳定。
	Name() string
	// Migrations 返回模块内嵌的 *.sql, 没有独立表结构时返回 nil。
	Migrations() fs.FS
	// Register 把模块的 HTTP 路由挂到 mux 上。
	Register(mux *http.ServeMux)
}
