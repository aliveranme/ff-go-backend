package savetransfer

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 本地扩展路由：官方 PHP routes.php 没有存档导出/导入，以下 4 条来自
// Python 本地服 fz_api/save_transfer.py 的 GM 功能，路径统一挂在 /api/v5 下。
const (
	pathExport     = "POST /api/v5/save_export"
	pathImportList = "GET /api/v5/save_import_list"
	pathImport     = "POST /api/v5/save_import"
	pathDelete     = "POST /api/v5/save_delete"
)

// Module 实现存档导出/导入的 4 条本地扩展 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	versions *dataver.Counter
	log      *slog.Logger
}

// New 构造存档导出/导入模块；proto 为空时只保留服务，不挂路由。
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

// Register 挂载 4 条存档导出/导入接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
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
		return map[string]any{
			"restored":        result.Restored,
			"preimport":       result.Preimport,
			"preimportSha256": result.PreimportSHA,
			"accountId":       result.AccountID,
			"roles":           result.Roles,
			"files":           result.Files,
			"need_restart":    result.NeedRestart,
			"diagnostics":     result.Diagnostics,
		}, nil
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

// OfficialPatterns 告知 fallback 这些端点已实现（本地扩展，不在官方路由表内）。
func (m *Module) OfficialPatterns() []string {
	return []string{pathExport, pathImportList, pathImport, pathDelete}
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
