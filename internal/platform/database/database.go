// Package database 打开纯 Go 的 SQLite 连接并执行各模块自带的迁移。
package database

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // 注册 "sqlite" 驱动
)

// SQLite 连接参数:
//   - busy_timeout: 写锁竞争时等待而不是立刻报 SQLITE_BUSY
//   - journal_mode=WAL: 读写并发, 崩溃后恢复更可靠
//   - foreign_keys=ON: SQLite 默认关闭外键约束
//   - synchronous=NORMAL: WAL 下兼顾安全与写入速度
const dsnParams = "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"

// Open 打开(必要时创建)位于 path 的 SQLite 数据库。
func Open(path string) (*sql.DB, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("database: empty path")
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("database: creating directory %q: %w", dir, err)
		}
	}

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+dsnParams)
	if err != nil {
		return nil, fmt.Errorf("database: opening %q: %w", path, err)
	}

	// SQLite 只允许一个写者, 单连接让并发请求排队, 避免相互撞 SQLITE_BUSY。
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	return db, nil
}
