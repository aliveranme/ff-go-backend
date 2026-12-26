package savetransfer

import "time"

const (
	formatName      = "ff-go-save"
	formatVersion   = 3
	legacyFormat    = "fzjh-save-export"
	legacyVersion   = 2
	progressArc     = "account/progress.json"
	accountFormat   = "ff-go-save-account"
	legacyAccount   = "fzjh-save-export-account"
	manifestPath    = "manifest.json"
	readmePath      = "README.txt"
	accountArc      = "account/account.json"
	backupSuffix    = ".zip"
	exportPrefix    = "fzjh_save_"
	preimportPrefix = "fzjh_save_preimport_"

	// Bound both the ZIP and the data read from its members.
	maxTotalBytes    = int64(64 << 20)
	maxFileBytes     = int64(16 << 20)
	maxArchiveBytes  = int64(96 << 20)
	maxManifestBytes = int64(1 << 20)
	maxFiles         = 500
	maxRoles         = 5
	maxBackupName    = 128
)

// Manifest 是 zip 内 manifest.json 的结构；也是 export/list/import 的响应投影。
type Manifest struct {
	Format    string         `json:"format"`
	Version   int            `json:"version"`
	CreatedAt string         `json:"createdAt"`
	AccountID string         `json:"accountId"`
	Roles     []ManifestRole `json:"roles"`
	Files     []ManifestFile `json:"files"`
}

// ManifestRole 描述一个被导出的角色。displayUserid 与 userid 同值，
// 是为了兼容 Python v2 备份与旧列表渲染。
type ManifestRole struct {
	RoleID        string `json:"roleId"`
	UserID        int64  `json:"userid"`
	DisplayUserID int64  `json:"displayUserid"`
	SlotIndex     int    `json:"slotIndex"`
	Active        bool   `json:"active"`
}

// ManifestFile 记录 zip 内一个数据文件的原始大小与 sha256。
type ManifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// accountDocument 是 account/account.json 的结构：账号级存档位清单。
type accountDocument struct {
	Format        string        `json:"format"`
	AccountID     string        `json:"accountId"`
	Active        int           `json:"active"`
	DisplayUserID int64         `json:"displayUserid"`
	Slots         []accountSlot `json:"slots"`
}

type accountSlot struct {
	Index         int    `json:"index"`
	RoleID        string `json:"roleId"`
	UserID        int64  `json:"userid"`
	DisplayUserID int64  `json:"displayUserid"`
	Active        bool   `json:"active"`
}

// BackupInfo 是 save_import_list 返回的一行；字段尽量贴合 Python 的 _scan()。
type BackupInfo struct {
	Name            string         `json:"name"`
	Size            int64          `json:"size"`
	SHA256          string         `json:"sha256"`
	MTime           int64          `json:"mtime"`
	CreatedAt       string         `json:"createdAt"`
	AccountID       string         `json:"accountId"`
	Roles           []ManifestRole `json:"roles"`
	Version         int            `json:"version"`
	ManifestVersion int            `json:"manifestVersion"`
	Files           int            `json:"files"`
	Auto            bool           `json:"auto"`
	Valid           bool           `json:"valid"`
	Error           string         `json:"error,omitempty"`
}

// ExportResult 是 save_export 的领域结果。Archive 是原始 zip 字节，
// HTTP 层以 base64 放进 archive 字段（无磁盘路径可暴露）。
type ExportResult struct {
	Name        string
	Size        int64
	Files       int
	SHA256      string
	Format      string
	Version     int
	CreatedAt   string
	Manifest    Manifest
	Archive     []byte
	Diagnostics map[string]any
}

// ImportResult 是 save_import 的领域结果。Preimport 只返回文件名，
// 不返回服务器路径。
type ImportResult struct {
	Restored      []string
	AccountID     string
	Roles         int
	Files         int
	Preimport     string
	PreimportSHA  string
	NeedRestart   bool
	ImportPending bool
	Diagnostics   map[string]any
}

// DeleteResult 是 save_delete 的领域结果。
type DeleteResult struct {
	Name    string
	Deleted []string
	Failed  []string
}

// roleSnapshot 是恢复事务需要的一个角色存档。
type roleSnapshot struct {
	RoleID    string
	UserID    int64
	SlotIndex int
	Document  []byte
}

// accountSnapshot 是导出/导入的完整账号进度快照。
type accountSnapshot struct {
	AccountID  string
	Active     int
	Roles      []roleSnapshot
	EmptySlots []int
	CreatedAt  time.Time
	Progress   *accountProgress
}

// parsedArchive 是已通过全部校验、可以进入恢复事务的备份。
type parsedArchive struct {
	Manifest Manifest
	Snapshot accountSnapshot
}
