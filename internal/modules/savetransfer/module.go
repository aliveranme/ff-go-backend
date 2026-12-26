package savetransfer

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Local extensions for stored backups and direct ZIP transfer.
const (
	pathExport        = "POST /api/v5/save_export"
	pathImportList    = "GET /api/v5/save_import_list"
	pathImport        = "POST /api/v5/save_import"
	pathDelete        = "POST /api/v5/save_delete"
	pathExportArchive = "POST /api/v5/save_export_archive"
	pathImportArchive = "POST /api/v5/save_import_archive"
)

// Module implements the local save transfer routes.
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	versions *dataver.Counter
	log      *slog.Logger
}

// New configures save transfer. The named backup routes require protocol keys.
func New(db *sql.DB, dataDir string, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	service, err := NewService(db, dataDir, log, opts...)
	if err != nil {
		return nil, err
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	return &Module{
		service:  service,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		versions: versions,
		log:      log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "savetransfer" }

// Migrations 实现 module.Module：备份是账号目录下的 zip，角色进度在既有
// role_saves 表中，本模块不建新表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务，供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register mounts the save transfer routes.
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || mux == nil {
		return
	}
	if m.proto == nil {
		return
	}
	mux.HandleFunc(pathExport, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		result, err := m.service.Export(r.Context(), officialapi.AccountID(r))
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"format":      result.Format,
			"version":     result.Version,
			"name":        result.Name,
			"size":        result.Size,
			"files":       result.Files,
			"sha256":      result.SHA256,
			"createdAt":   result.CreatedAt,
			"manifest":    result.Manifest,
			"archive":     base64.StdEncoding.EncodeToString(result.Archive),
			"encoding":    "base64",
			"contentType": "application/zip",
			"diagnostics": result.Diagnostics,
		}, nil
	}))
	mux.HandleFunc(pathImportList, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		list, err := m.service.List(r.Context(), officialapi.AccountID(r))
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []BackupInfo{}
		}
		return map[string]any{"list": list}, nil
	}))
	mux.HandleFunc(pathImport, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		result, err := m.service.Import(r.Context(), officialapi.AccountID(r), stringParam(p, "name"), stringParam(p, "sha256"))
		if err != nil {
			return nil, err
		}
		return importResponse(result), nil
	}))
	mux.HandleFunc(pathDelete, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		result, err := m.service.Delete(r.Context(), officialapi.AccountID(r), stringParam(p, "name"), stringParam(p, "sha256"))
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"name":    result.Name,
			"deleted": result.Deleted,
			"count":   len(result.Deleted),
			"failed":  result.Failed,
		}, nil
	}))
}

// RegisterLocalArchives exposes raw ZIP transfer over a loopback deployment.
func (m *Module) RegisterLocalArchives(mux *http.ServeMux) {
	mux.HandleFunc(pathExportArchive, m.exportArchive)
	mux.HandleFunc(pathImportArchive, m.importArchive)
}

// OfficialPatterns reports the registered business-envelope routes.
func (m *Module) OfficialPatterns() []string {
	if m.proto == nil {
		return nil
	}
	return []string{pathExport, pathImportList, pathImport, pathDelete}
}

func importResponse(result ImportResult) map[string]any {
	return map[string]any{
		"restored":        result.Restored,
		"preimport":       result.Preimport,
		"preimportSha256": result.PreimportSHA,
		"accountId":       result.AccountID,
		"roles":           result.Roles,
		"files":           result.Files,
		"need_restart":    result.NeedRestart,
		"importPending":   result.ImportPending,
		"diagnostics":     result.Diagnostics,
	}
}

// The raw endpoints are local tools. The explicit uuid header selects the
// destination; the uploaded account ID and incoming userid headers cannot.
func localTransferAccount(w http.ResponseWriter, r *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		http.Error(w, "save transfer is available only over loopback", http.StatusForbidden)
		return "", false
	}
	accountID := strings.TrimSpace(r.Header.Get("uuid"))
	if accountID == "" {
		http.Error(w, "an explicit uuid header is required", http.StatusBadRequest)
		return "", false
	}
	return accountID, true
}

func (m *Module) exportArchive(w http.ResponseWriter, r *http.Request) {
	accountID, ok := localTransferAccount(w, r)
	if !ok {
		return
	}
	result, err := m.service.Export(r.Context(), accountID)
	if err != nil {
		m.failArchive(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": result.Name}))
	w.Header().Set("Content-Length", strconv.FormatInt(result.Size, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Save-SHA256", result.SHA256)
	if _, err := w.Write(result.Archive); err != nil {
		m.log.Debug("writing save archive", "err", err)
	}
}

func (m *Module) importArchive(w http.ResponseWriter, r *http.Request) {
	accountID, ok := localTransferAccount(w, r)
	if !ok {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/zip" {
		http.Error(w, "expected application/zip", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > maxArchiveBytes {
		m.failArchive(w, ErrLimit)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxArchiveBytes)
	archive, err := io.ReadAll(r.Body)
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		m.failArchive(w, ErrLimit)
		return
	}
	if err != nil {
		m.failArchive(w, ErrManifest)
		return
	}
	result, err := m.service.importUploaded(r.Context(), accountID, archive, r.Header.Get("X-Save-SHA256"))
	if err != nil {
		m.failArchive(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m.resp.Plain(w, map[string]any{"errcode": 0, "data": importResponse(result)})
}

func (m *Module) failArchive(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrAccountMismatch):
		http.Error(w, "backup or role does not match the destination account", http.StatusConflict)
	case errors.Is(err, ErrLimit):
		http.Error(w, "backup exceeds size or file limits", http.StatusRequestEntityTooLarge)
	case errors.Is(err, ErrEmptyAccount):
		http.Error(w, "account or backup has no role saves", http.StatusUnprocessableEntity)
	case errors.Is(err, ErrChecksum):
		http.Error(w, "backup checksum mismatch", http.StatusUnprocessableEntity)
	case errors.Is(err, ErrManifest), errors.Is(err, ErrTraversal), errors.Is(err, ErrDuplicate):
		http.Error(w, "invalid save archive", http.StatusUnprocessableEntity)
	default:
		m.log.Error("local save transfer failed", "err", err)
		http.Error(w, "save transfer failed", http.StatusInternalServerError)
	}
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, m.params(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

// decodeBody 解出官方请求体（FZJH03 解密 + 本地探针明文回退）。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: request body", ErrManifest)
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: request json", ErrManifest)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// params 合并 query 与 body（body 优先）。
func (m *Module) params(r *http.Request, body map[string]any) map[string]any {
	out := make(map[string]any, len(body)+4)
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	for key, value := range body {
		out[key] = value
	}
	return out
}

// ok 写出成功应答；缺少 dataVer 时补进程级单调版本号。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.versions.Next()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode；未预期错误只记日志，对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidName):
		m.resp.Error(w, r, 1, "备份名不合法")
	case errors.Is(err, ErrBackupNotFound):
		m.resp.Error(w, r, 1, "备份不存在或内容已变化，请刷新列表")
	case errors.Is(err, ErrChecksum):
		m.resp.Error(w, r, 1, "备份校验失败（sha256 不符）")
	case errors.Is(err, ErrManifest):
		m.resp.Error(w, r, 1, "备份内容无效（manifest/文件校验失败）")
	case errors.Is(err, ErrAccountMismatch):
		m.resp.Error(w, r, 1, "备份属于其他账号，拒绝导入")
	case errors.Is(err, ErrLimit):
		m.resp.Error(w, r, 1, "备份超出大小或文件数限制")
	case errors.Is(err, ErrTraversal):
		m.resp.Error(w, r, 1, "备份包含非法路径")
	case errors.Is(err, ErrDuplicate):
		m.resp.Error(w, r, 1, "备份条目重复")
	case errors.Is(err, ErrEmptyAccount):
		m.resp.Error(w, r, 1, "当前账号没有可导出的角色存档")
	case errors.Is(err, ErrState):
		m.resp.Error(w, r, 1, "账号存档状态异常，无法安全导出")
	case errors.Is(err, ErrBackupFailed):
		m.resp.Error(w, r, 1, "导入前备份失败，已中止")
	case errors.Is(err, ErrRestore):
		m.log.Error("save import rolled back", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "存档导入失败，事务已回滚")
	default:
		m.log.Error("savetransfer request failed", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "服务器内部错误")
	}
}

func stringParam(params map[string]any, key string) string {
	value, ok := params[key]
	if !ok || value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}
