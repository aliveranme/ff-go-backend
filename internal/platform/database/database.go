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
//   - _txlock=immediate: 事务在 Begin 时直接取写锁, 避免 deferred 读升级写导致
//     的 SQLITE_BUSY 死锁(多连接池下必须)
//   - journal_mode=WAL: 读连接可与写者并发, 崩溃后恢复更可靠
//   - foreign_keys=ON: SQLite 默认关闭外键约束
//   - synchronous=NORMAL: WAL 下兼顾安全与写入速度
const dsnParams = "?_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"

// defaultMaxOpenConns 允许多个读连接并发; 写事务由 _txlock=immediate +
// busy_timeout 串行化。SQLite 仍只有一个写者, 这里限制的是等待队列长度。
const defaultMaxOpenConns = 8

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

	db.SetMaxOpenConns(defaultMaxOpenConns)
	db.SetMaxIdleConns(defaultMaxOpenConns)
	db.SetConnMaxLifetime(0)

	return db, nil
}
