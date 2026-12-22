package account

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 本模块在角色档里的命名空间。
//
// 官方把改名标记放在 tbl_user.isChangeName, 把实名结果放在
// tbl_attr_source / 防沉迷外部系统, 把上下线上报交给国家系统; 单机没有这些
// 表, 统一收进角色档的 _account, 与 roledata.Update 同一次落盘, 不开新表。
//
// 隐私取舍: 实名只存脱敏后的姓名/身份证号, 上下线事件的 pi 只存哈希, 不保留
// 原始证件号、真实姓名和可反查的实名标识。
const (
	stateKey = "_account"

	stateVersion int64 = 1

	// dailyMiscStateKey 是 dailymisc 模块的登录奖励账本字段名。
	// delete_login_yuanbao_cache 只是官方测试路由, 要清的是"今天领过没有",
	// 所以这里按同一个字段名精确清 login, 不另存一份缓存。
	dailyMiscStateKey = "_dailyMiscState"

	maxSessions    = 100
	maxSessionText = 64

	maxAttrVersions       = 20
	maxAttrPaths          = 200
	maxAttrEntries        = 500
	maxAttrEntriesPerPath = 20
	maxAttrExtraKeys      = 10
	maxAttrExtraText      = 128
	maxAttrText           = 64
)

var errCorruptState = errors.New("account: corrupt role state")

// accountState 是角色档 _account 的完整结构。
type accountState struct {
	Version  int64           `json:"version"`
	RealName *realNameRecord `json:"realname,omitempty"`
	Profile  profileState    `json:"profile"`
	Sessions []sessionEvent  `json:"sessions,omitempty"`
	Attr     attrLogs        `json:"attr"`
}

// realNameRecord 只保留脱敏字段: 原始姓名/证件号不落盘。
type realNameRecord struct {
	AI         string `json:"ai"`
	NameMasked string `json:"name"`
	IDMasked   string `json:"idNum"`
	Adult      bool   `json:"adult"`
	Status     int64  `json:"status"`
	TS         int64  `json:"ts"`
}

// profileState 是改名档案; 没有保存原名的必要。
type profileState struct {
	NameChangedAt int64 `json:"nameChangedAt,omitempty"`
}

// sessionEvent 是一条上下线行为数据。PI 是实名系统返回的用户标识,
// 属于可反查的隐私字段, 这里只存哈希前 16 位。
type sessionEvent struct {
	Key string `json:"k"`
	No  string `json:"no,omitempty"`
	AI  string `json:"ai,omitempty"`
	SI  string `json:"si,omitempty"`
	PIH string `json:"pih,omitempty"`
	BT  int64  `json:"bt,omitempty"`
	OT  int64  `json:"ot,omitempty"`
	CT  int64  `json:"ct,omitempty"`
	TS  int64  `json:"ts"`
}

// attrLogs 是 upload_attr_log 的版本账 (官方 tbl_attr_source)。
type attrLogs struct {
	Order   []string              `json:"order,omitempty"`
	Records map[string]attrRecord `json:"records,omitempty"`
}

type attrRecord struct {
	CodeVersion string      `json:"codeVersion"`
	AttrName    string      `json:"attrName"`
	LogVersion  string      `json:"logVersion"`
	TS          int64       `json:"ts"`
	Entries     []attrEntry `json:"entries,omitempty"`
}

type attrEntry struct {
	Path   string         `json:"path"`
	Start  int64          `json:"startTime,omitempty"`
	Finish int64          `json:"finishTime,omitempty"`
	Value  int64          `json:"value,omitempty"`
	Extra  map[string]any `json:"extra,omitempty"`
}

func newAccountState() *accountState {
	st := &accountState{Version: stateVersion}
	st.normalize()
	return st
}

// loadAccountState 读取角色档状态; 损坏时报错, 不清零
// (清零会把已实名/已改名状态重新放开)。
func loadAccountState(role *roledata.Role) (*accountState, error) {
	raw := strings.TrimSpace(role.String(stateKey))
	if raw == "" {
		return newAccountState(), nil
	}
	var st accountState
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&st); err != nil {
		return nil, fmt.Errorf("account: decoding role state: %w", errCorruptState)
	}
	if st.Version > stateVersion {
		return nil, fmt.Errorf("account: unsupported state version %d: %w", st.Version, errCorruptState)
	}
	st.Version = stateVersion
	st.normalize()
	return &st, nil
}

// storeAccountState 把状态写回角色档; 落盘由 roledata.Update 负责。
func storeAccountState(role *roledata.Role, st *accountState) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("account: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *accountState) normalize() {
	if st.RealName != nil {
		st.RealName.AI = capText(st.RealName.AI, maxSessionText)
	}
	if len(st.Sessions) > maxSessions {
		st.Sessions = append([]sessionEvent(nil), st.Sessions[len(st.Sessions)-maxSessions:]...)
	}
	if st.Attr.Records == nil {
		st.Attr.Records = map[string]attrRecord{}
	}
	if len(st.Attr.Order) > maxAttrVersions {
		drop := st.Attr.Order[:len(st.Attr.Order)-maxAttrVersions]
		for _, version := range drop {
			delete(st.Attr.Records, version)
		}
		st.Attr.Order = append([]string(nil), st.Attr.Order[len(st.Attr.Order)-maxAttrVersions:]...)
	}
	for version, record := range st.Attr.Records {
		if len(record.Entries) > maxAttrEntries {
			record.Entries = append([]attrEntry(nil), record.Entries[len(record.Entries)-maxAttrEntries:]...)
		}
		record.CodeVersion = capText(record.CodeVersion, maxAttrText)
		record.AttrName = capText(record.AttrName, maxAttrText)
		st.Attr.Records[version] = record
	}
}

// mutateAccount 在角色写锁内读取/修改 _account 后统一落盘。
func (m *Module) mutateAccount(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *accountState) error) error {
	return m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadAccountState(role)
		if err != nil {
			return err
		}
		if err := fn(role, st); err != nil {
			return err
		}
		return storeAccountState(role, st)
	})
}

func capText(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func hashToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:16]
}
