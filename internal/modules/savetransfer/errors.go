package savetransfer

import "errors"

// 领域错误。HTTP 层按这些哨兵把失败映射成官方 errcode；具体细节只进日志，
// 不随响应返回，避免泄漏服务器路径或账号数据。
var (
	// ErrInvalidName 表示备份文件名不合法（空、含路径分隔符、含 .. 或不符合命名规则）。
	ErrInvalidName = errors.New("savetransfer: invalid backup name")
	// ErrBackupNotFound 表示账号自己的备份目录里没有该文件，或内容已变化。
	ErrBackupNotFound = errors.New("savetransfer: backup not found")
	// ErrChecksum 表示 manifest/文件 sha256 不符，或调用方给出的摘要已过期。
	ErrChecksum = errors.New("savetransfer: checksum mismatch")
	// ErrManifest 表示 manifest/account 文档结构、版本或交叉引用不合法。
	ErrManifest = errors.New("savetransfer: invalid manifest")
	// ErrAccountMismatch 表示备份属于另一个账号（或角色档 userid 与存档位不符）。
	ErrAccountMismatch = errors.New("savetransfer: backup belongs to another account")
	// ErrLimit 表示文件数、单文件或总解压大小超过上限。
	ErrLimit = errors.New("savetransfer: archive exceeds limits")
	// ErrTraversal 表示 zip 内出现绝对路径、..、反斜杠或非规范路径（zip-slip）。
	ErrTraversal = errors.New("savetransfer: unsafe archive path")
	// ErrDuplicate 表示 zip/manifest/目录中出现同名条目。
	ErrDuplicate = errors.New("savetransfer: duplicate archive entry")
	// ErrEmptyAccount 表示当前账号没有可导出的角色档（导入也拒绝清空账号）。
	ErrEmptyAccount = errors.New("savetransfer: account has no role saves")
	// ErrState 表示 SQLite 里的存档位/角色档关系自相矛盾，无法安全导出。
	ErrState = errors.New("savetransfer: inconsistent account save state")
	// ErrBackupFailed 表示导入前的快照备份失败，导入已中止。
	ErrBackupFailed = errors.New("savetransfer: pre-import backup failed")
	// ErrRestore 包装导入事务失败；事务已回滚。
	ErrRestore = errors.New("savetransfer: restore transaction failed")
)
