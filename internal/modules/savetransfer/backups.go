package savetransfer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

var backupNamePattern = regexp.MustCompile(`^fzjh_save_(?:preimport_)?[0-9_]+\.zip$`)

type backupRecord struct {
	Name     string
	Size     int64
	SHA256   string
	Manifest Manifest
	Data     []byte
}

// accountDir 把账号映射到独立备份目录：sha256(accountId)[:16]。
// 目录名不含账号明文，也不受 uuid 中的路径字符影响；list/import/delete
// 只在当前账号目录内工作，天然隔离其他账号的备份。
func (s *Service) accountDir(accountID string) string {
	sum := sha256.Sum256([]byte(accountID))
	return filepath.Join(s.root, hex.EncodeToString(sum[:16]))
}

// backupPath 返回当前账号目录下的备份路径，并再次确认不越出目录。
func (s *Service) backupPath(accountID, name string) (string, error) {
	dir := s.accountDir(accountID)
	target := filepath.Join(dir, name)
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
		filepath.IsAbs(rel) || rel != name {
		return "", fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	return target, nil
}

// validateBackupName 只接受纯文件名 fzjh_save_[preimport_]digits.zip。
// 拒绝目录分隔符、反斜杠、..、绝对路径与控制字符，因此 delete 不可能越出账号目录。
func validateBackupName(name string) error {
	if name == "" || len(name) > maxBackupName || name != path.Base(name) ||
		strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") ||
		strings.TrimSpace(name) != name {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	if !backupNamePattern.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	return nil
}

// ensureUniqueName 拒绝大小写不同的同名副本（Windows 上同名文件无法共存，
// 但手工拷贝/大小写敏感文件系统可能出现）。删除/导入都要求名称唯一。
func ensureUniqueName(dir, name string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("savetransfer: listing backups: %w", err)
	}
	matches := 0
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			matches++
			if entry.Name() != name {
				return fmt.Errorf("%w: %q", ErrDuplicate, name)
			}
		}
	}
	if matches > 1 {
		return fmt.Errorf("%w: %q", ErrDuplicate, name)
	}
	return nil
}

// writeBackup 把快照编码成 zip，并以 O_EXCL 唯一名写入账号目录。
// 返回的 Data 供 save_export 转 base64；preimport 备份只用文件本身。
func (s *Service) writeBackup(_ context.Context, accountID string, snapshot accountSnapshot, prefix string) (backupRecord, error) {
	data, manifest, err := encodeArchive(snapshot)
	if err != nil {
		return backupRecord{}, err
	}
	if int64(len(data)) > maxArchiveBytes {
		return backupRecord{}, fmt.Errorf("%w: zip is %d bytes", ErrLimit, len(data))
	}
	dir := s.accountDir(accountID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return backupRecord{}, fmt.Errorf("savetransfer: creating backup dir: %w", err)
	}

	temp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return backupRecord{}, fmt.Errorf("savetransfer: creating temp backup: %w", err)
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return backupRecord{}, fmt.Errorf("savetransfer: writing backup: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return backupRecord{}, fmt.Errorf("savetransfer: syncing backup: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return backupRecord{}, fmt.Errorf("savetransfer: closing backup: %w", err)
	}
	// 落盘后重开 zip 复核每个条目的 size/sha256，防止短写或截断的包被当成成功。
	if err := verifyWrittenArchive(tempName, manifest); err != nil {
		_ = os.Remove(tempName)
		return backupRecord{}, err
	}

	now := s.now().UTC()
	base := prefix + now.Format("20060102_150405") + fmt.Sprintf("_%06d", now.Nanosecond()/1000)
	var target, name string
	published := false
	for attempt := 0; attempt < 100; attempt++ {
		name = base + backupSuffix
		if attempt > 0 {
			name = fmt.Sprintf("%s_%d%s", base, attempt+1, backupSuffix)
		}
		target = filepath.Join(dir, name)
		if _, statErr := os.Lstat(target); statErr == nil {
			continue
		} else if !errors.Is(statErr, os.ErrNotExist) {
			_ = os.Remove(tempName)
			return backupRecord{}, fmt.Errorf("savetransfer: checking backup name: %w", statErr)
		}
		if err := renameWithRetry(tempName, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			_ = os.Remove(tempName)
			return backupRecord{}, fmt.Errorf("savetransfer: publishing backup: %w", err)
		}
		published = true
		break
	}
	if !published {
		_ = os.Remove(tempName)
		return backupRecord{}, fmt.Errorf("%w: too many backups in the same microsecond", ErrLimit)
	}
	syncDir(dir)

	sum := sha256.Sum256(data)
	return backupRecord{
		Name:     name,
		Size:     int64(len(data)),
		SHA256:   hex.EncodeToString(sum[:]),
		Manifest: manifest,
		Data:     data,
	}, nil
}

// readBackup 读取当前账号目录内的指定备份，拒绝符号链接/非普通文件，
// 并在读取时重新计算 sha256（调用方可用它校验 sha256 参数）。
func (s *Service) readBackup(accountID, name string) ([]byte, string, error) {
	if err := validateBackupName(name); err != nil {
		return nil, "", err
	}
	dir := s.accountDir(accountID)
	if err := ensureUniqueName(dir, name); err != nil {
		return nil, "", err
	}
	target, err := s.backupPath(accountID, name)
	if err != nil {
		return nil, "", err
	}
	return readBackupFile(target, name)
}

func readBackupFile(target, name string) ([]byte, string, error) {
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, "", fmt.Errorf("%w: %s", ErrBackupNotFound, name)
	case err != nil:
		return nil, "", fmt.Errorf("savetransfer: reading backup stat: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, "", fmt.Errorf("%w: %s", ErrBackupNotFound, name)
	}
	if info.Size() > maxArchiveBytes {
		return nil, "", fmt.Errorf("%w: %s is %d bytes", ErrLimit, name, info.Size())
	}
	file, err := os.Open(target)
	if err != nil {
		return nil, "", fmt.Errorf("savetransfer: opening backup: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxArchiveBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("savetransfer: reading backup: %w", err)
	}
	if int64(len(data)) > maxArchiveBytes {
		return nil, "", fmt.Errorf("%w: %s is larger than %d bytes", ErrLimit, name, maxArchiveBytes)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

// listBackups 只扫描当前账号目录。损坏/异账号备份也会列出（valid=false），
// 方便玩家删除，但绝不会进入导入流程。
func (s *Service) listBackups(accountID string) ([]BackupInfo, error) {
	dir := s.accountDir(accountID)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("savetransfer: listing backups: %w", err)
	}
	out := make([]BackupInfo, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || validateBackupName(name) != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		row := BackupInfo{
			Name:  name,
			Size:  info.Size(),
			MTime: info.ModTime().Unix(),
			Auto:  strings.HasPrefix(name, preimportPrefix),
			Valid: true,
		}
		data, digest, scanErr := readBackupFile(filepath.Join(dir, name), name)
		row.SHA256 = digest
		var parsed *parsedArchive
		if scanErr == nil {
			parsed, scanErr = parseArchive(data, accountID, !row.Auto)
		}
		if scanErr != nil {
			row.Valid = false
			row.Error = "备份文件损坏或不属于当前账号"
			out = append(out, row)
			continue
		}
		manifest := parsed.Manifest
		row.CreatedAt = manifest.CreatedAt
		row.AccountID = manifest.AccountID
		row.Roles = manifest.Roles
		if row.Roles == nil {
			row.Roles = []ManifestRole{}
		}
		row.Version = manifest.Version
		row.ManifestVersion = manifest.Version
		row.Files = len(manifest.Files)
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MTime != out[j].MTime {
			return out[i].MTime > out[j].MTime
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

// deleteBackup 只删除当前账号目录下的一个普通文件；可选 sha256 防止删到
// 列表刷新后被替换的内容。同名多副本一律拒绝，由玩家刷新后重试。
func (s *Service) deleteBackup(accountID, name, expectedSHA string) error {
	if err := validateBackupName(name); err != nil {
		return err
	}
	dir := s.accountDir(accountID)
	if err := ensureUniqueName(dir, name); err != nil {
		return err
	}
	target, err := s.backupPath(accountID, name)
	if err != nil {
		return err
	}
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%w: %s", ErrBackupNotFound, name)
	case err != nil:
		return fmt.Errorf("savetransfer: stating backup: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrBackupNotFound, name)
	}
	if expectedSHA != "" {
		actual, err := fileSHA256(target)
		if err != nil {
			return err
		}
		if !strings.EqualFold(actual, expectedSHA) {
			return fmt.Errorf("%w: %s", ErrChecksum, name)
		}
	}
	if err := os.Remove(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrBackupNotFound, name)
		}
		return fmt.Errorf("savetransfer: deleting backup: %w", err)
	}
	return nil
}

// verifyWrittenArchive reopens a written zip and checks every manifest member's
// uncompressed size and sha256 against the in-memory manifest.
func verifyWrittenArchive(filename string, manifest Manifest) error {
	reader, err := zip.OpenReader(filename)
	if err != nil {
		return fmt.Errorf("%w: reopening written backup: %v", ErrManifest, err)
	}
	defer reader.Close()
	entries := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		entries[file.Name] = file
	}
	if _, ok := entries[manifestPath]; !ok {
		return fmt.Errorf("%w: written backup missing manifest", ErrManifest)
	}
	for _, declared := range manifest.Files {
		file, ok := entries[declared.Path]
		if !ok {
			return fmt.Errorf("%w: written backup missing %s", ErrManifest, declared.Path)
		}
		stream, err := file.Open()
		if err != nil {
			return fmt.Errorf("%w: opening written %s: %v", ErrManifest, declared.Path, err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(stream, declared.Size+1))
		_ = stream.Close()
		if readErr != nil {
			return fmt.Errorf("%w: reading written %s: %v", ErrManifest, declared.Path, readErr)
		}
		if int64(len(raw)) != declared.Size {
			return fmt.Errorf("%w: written %s size %d (manifest %d)", ErrChecksum, declared.Path, len(raw), declared.Size)
		}
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), declared.SHA256) {
			return fmt.Errorf("%w: written %s sha256", ErrChecksum, declared.Path)
		}
	}
	return nil
}

func renameWithRetry(from, to string) error {
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		err = os.Rename(from, to)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || !isTransientRenameError(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	return err
}

func isTransientRenameError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "being used by another process") ||
		strings.Contains(text, "access is denied") ||
		strings.Contains(text, "permission denied") ||
		strings.Contains(text, "sharing violation")
}

func syncDir(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}

func fileSHA256(filename string) (string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return "", fmt.Errorf("savetransfer: hashing backup: %w", err)
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, maxArchiveBytes+1))
	if err != nil {
		return "", fmt.Errorf("savetransfer: hashing backup: %w", err)
	}
	if size > maxArchiveBytes {
		return "", ErrLimit
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
