package savetransfer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
)

// Service 是存档导出/导入的领域入口。
//
// 数据源是当前认证账号在 SQLite 的 role_saves/account_slots；备份文件写在
// <FF_DATA_DIR>/backups/<sha256(accountId)[:16]>/ 下。导出/导入/删除按账号
// 串行化，导入在单个 SQLite 事务里整体替换账号进度。
type Service struct {
	db    *sql.DB
	root  string
	log   *slog.Logger
	now   func() time.Time
	locks accountLocks
}

// Option 配置领域服务（测试时钟/备份根目录）。
type Option func(*Service)

// WithClock 替换时钟（备份命名、manifest createdAt、updated_at_ms）。
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// WithBackupDir 覆盖备份根目录；默认是 <dataDir>/backups。
func WithBackupDir(dir string) Option {
	return func(s *Service) {
		if strings.TrimSpace(dir) != "" {
			s.root = filepath.Clean(dir)
		}
	}
}

// NewService 构造领域服务。
func NewService(db *sql.DB, dataDir string, log *slog.Logger, opts ...Option) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("savetransfer: database handle is required")
	}
	if log == nil {
		log = slog.Default()
	}
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "data"
	}
	service := &Service{
		db:   db,
		root: filepath.Join(filepath.Clean(dataDir), "backups"),
		log:  log,
		now:  time.Now,
	}
	for _, opt := range opts {
		opt(service)
	}
	return service, nil
}

// Export 实现 POST /api/v5/save_export。
func (s *Service) Export(ctx context.Context, accountID string) (ExportResult, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ExportResult{}, fmt.Errorf("%w: empty account id", ErrState)
	}
	unlock := s.locks.lock(accountID)
	defer unlock()

	started := time.Now()
	snapshot, err := s.snapshotAccount(ctx, accountID)
	if err != nil {
		return ExportResult{}, err
	}
	if len(snapshot.Roles) == 0 {
		return ExportResult{}, ErrEmptyAccount
	}
	record, err := s.writeBackup(ctx, accountID, snapshot, exportPrefix)
	if err != nil {
		return ExportResult{}, err
	}
	return ExportResult{
		Name:      record.Name,
		Size:      record.Size,
		Files:     len(record.Manifest.Files),
		SHA256:    record.SHA256,
		Format:    record.Manifest.Format,
		Version:   record.Manifest.Version,
		CreatedAt: record.Manifest.CreatedAt,
		Manifest:  record.Manifest,
		Archive:   record.Data,
		Diagnostics: map[string]any{
			"format":       record.Manifest.Format,
			"version":      record.Manifest.Version,
			"createdAt":    record.Manifest.CreatedAt,
			"roles":        len(record.Manifest.Roles),
			"totalFiles":   len(record.Manifest.Files),
			"elapsedMs":    time.Since(started).Milliseconds(),
			"snapshotFrom": "sqlite",
		},
	}, nil
}

// List 实现 GET /api/v5/save_import_list，只返回当前账号目录下的备份。
func (s *Service) List(ctx context.Context, accountID string) ([]BackupInfo, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, fmt.Errorf("%w: empty account id", ErrState)
	}
	unlock := s.locks.lock(accountID)
	defer unlock()
	return s.listBackups(accountID)
}

// Import 实现 POST /api/v5/save_import。
//
// 顺序：校验全部内容 → 生成 preimport 备份 → 单事务替换 role_saves/account_slots。
// 任一步失败都不会留下半套存档；重复导入同一备份得到相同状态（幂等）。
func (s *Service) Import(ctx context.Context, accountID, name, sha256Hex string) (ImportResult, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ImportResult{}, fmt.Errorf("%w: empty account id", ErrState)
	}
	if err := validateBackupName(strings.TrimSpace(name)); err != nil {
		return ImportResult{}, err
	}
	name = strings.TrimSpace(name)
	sha256Hex = strings.ToLower(strings.TrimSpace(sha256Hex))
	if sha256Hex != "" && !sha256Pattern.MatchString(sha256Hex) {
		return ImportResult{}, fmt.Errorf("%w: sha256 argument", ErrChecksum)
	}

	unlock := s.locks.lock(accountID)
	defer unlock()

	started := time.Now()
	data, digest, err := s.readBackup(accountID, name)
	if err != nil {
		return ImportResult{}, err
	}
	if sha256Hex != "" && !strings.EqualFold(sha256Hex, digest) {
		// 列表刷新后文件被替换：按“备份不存在/内容已变化”处理，避免导入未知内容。
		return ImportResult{}, fmt.Errorf("%w: %s sha256 changed", ErrBackupNotFound, name)
	}
	parsed, err := parseArchive(data, accountID, !strings.HasPrefix(name, preimportPrefix))
	if err != nil {
		return ImportResult{}, err
	}
	if len(parsed.Snapshot.Roles) == 0 && !isPortable(parsed.Manifest) {
		return ImportResult{}, ErrEmptyAccount
	}
	return s.applyImport(ctx, accountID, parsed, importSource{name: name, digest: digest, started: started})
}

type importSource struct {
	name    string
	digest  string
	started time.Time
	upload  bool
}

func (s *Service) importUploaded(ctx context.Context, accountID string, archive []byte, expectedSHA string) (ImportResult, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ImportResult{}, ErrAccountMismatch
	}
	if int64(len(archive)) > maxArchiveBytes {
		return ImportResult{}, ErrLimit
	}
	started := time.Now()
	sum := sha256.Sum256(archive)
	digest := hex.EncodeToString(sum[:])
	if expectedSHA = strings.TrimSpace(expectedSHA); expectedSHA != "" && !strings.EqualFold(expectedSHA, digest) {
		return ImportResult{}, ErrChecksum
	}
	parsed, err := parseArchive(archive, "", true)
	if err != nil {
		return ImportResult{}, err
	}
	if !isPortable(parsed.Manifest) {
		return ImportResult{}, fmt.Errorf("%w: upload requires a portable archive", ErrManifest)
	}
	unlock := s.locks.lock(accountID)
	defer unlock()
	return s.applyImport(ctx, accountID, parsed, importSource{digest: digest, started: started, upload: true})
}

func (s *Service) applyImport(ctx context.Context, accountID string, parsed *parsedArchive, source importSource) (ImportResult, error) {
	preimport, receipt, err := s.restoreAccount(ctx, accountID, parsed.Snapshot, source.upload)
	if err != nil {
		if preimport.Name != "" {
			s.log.Debug("preimport backup retained after rollback", "backup", preimport.Name)
		}
		return ImportResult{}, err
	}

	restored := make([]string, 0, len(parsed.Manifest.Files))
	for _, file := range parsed.Manifest.Files {
		restored = append(restored, file.Path)
	}
	return ImportResult{
		Restored:      restored,
		AccountID:     accountID,
		Roles:         len(parsed.Manifest.Roles),
		Files:         len(parsed.Manifest.Files),
		Preimport:     preimport.Name,
		PreimportSHA:  preimport.SHA256,
		NeedRestart:   false,
		ImportPending: receipt != "",
		Diagnostics: map[string]any{
			"archive":       source.name,
			"archiveSha256": source.digest,
			"formatVersion": parsed.Manifest.Version,
			"files":         len(parsed.Manifest.Files),
			"roles":         len(parsed.Manifest.Roles),
			"preimport":     preimport.Name,
			"importPending": receipt != "",
			"stages":        []string{"validate", "preimport", "transaction", "commit"},
			"transaction":   "committed",
			"elapsedMs":     time.Since(source.started).Milliseconds(),
			"stateSource":   "sqlite",
		},
	}, nil
}

// Delete 实现 POST /api/v5/save_delete：只删除当前账号自己的备份。
func (s *Service) Delete(ctx context.Context, accountID, name, sha256Hex string) (DeleteResult, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return DeleteResult{}, fmt.Errorf("%w: empty account id", ErrState)
	}
	name = strings.TrimSpace(name)
	if err := validateBackupName(name); err != nil {
		return DeleteResult{}, err
	}
	sha256Hex = strings.ToLower(strings.TrimSpace(sha256Hex))
	if sha256Hex != "" && !sha256Pattern.MatchString(sha256Hex) {
		return DeleteResult{}, fmt.Errorf("%w: sha256 argument", ErrChecksum)
	}

	unlock := s.locks.lock(accountID)
	defer unlock()
	if err := s.deleteBackup(accountID, name, sha256Hex); err != nil {
		return DeleteResult{}, err
	}
	return DeleteResult{Name: name, Deleted: []string{name}, Failed: []string{}}, nil
}
