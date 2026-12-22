package battle

import (
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把战斗结果写进
	// fzjh_pvp_fight_result / fzjh_pvp_fight_attr 两张 MySQL 表; 本服没有
	// PVP 库, 按角色把上传结果合并进存档的 _battle, 与角色档同一次
	// roledata.Update 落盘。
	stateKey = "_battle"

	// stateVersion 是 _battle 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// maxResults 是角色档里保留的上传结果条数上限, 防止反复上传撑大存档。
	maxResults = 32
)

// fightRecord 是一条 PVP 战斗结果 (官方 fzjh_pvp_fight_result 一行)。
//
// 官方用自增 id 作主键; 本服在角色档里维护单调递增的 id, 并在响应用不到
// 时只作为幂等记录标识。create_time 用秒级 Unix 时间, 避免客户端时区差异。
type fightRecord struct {
	ID             int64  `json:"id"`
	RoleID         int64  `json:"role_id"`
	TargetID       int64  `json:"target_id"`
	RoleName       string `json:"role_name,omitempty"`
	TargetName     string `json:"target_name,omitempty"`
	RoleChannel    string `json:"role_channel,omitempty"`
	TargetChannel  string `json:"target_channel,omitempty"`
	RandomSeed     string `json:"random_seed,omitempty"`
	FightKey       string `json:"fight_key,omitempty"`
	Result         string `json:"result"`
	TotalFightTime string `json:"total_fight_time,omitempty"`
	FilePath       string `json:"file_path"`
	Version        int64  `json:"version,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

// state 是 _battle 的完整结构。
type state struct {
	Version int64         `json:"version"`
	NextID  int64         `json:"next_id"`
	Results []fightRecord `json:"results,omitempty"`
}

// loadState 读取角色档状态; 空字段视为新账。
func loadState(role *roledata.Role) (*state, error) {
	st := &state{Version: stateVersion}
	if raw := strings.TrimSpace(role.String(stateKey)); raw != "" {
		if err := json.Unmarshal([]byte(raw), st); err != nil {
			return nil, fmt.Errorf("battle: decoding role state: %w", ErrCorruptState)
		}
		if st.Version > stateVersion {
			return nil, fmt.Errorf("battle: unsupported state version %d: %w", st.Version, ErrCorruptState)
		}
	}
	st.Version = stateVersion
	st.normalize()
	return st, nil
}

// saveState 把状态写回角色档; 落盘由 roledata.Update 统一负责。
func saveState(role *roledata.Role, st *state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("battle: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) normalize() {
	if st.Version < stateVersion {
		st.Version = stateVersion
	}
	if st.NextID < 0 {
		st.NextID = 0
	}
	for at := range st.Results {
		st.Results[at].Result = strings.TrimSpace(st.Results[at].Result)
		st.Results[at].FilePath = strings.TrimSpace(st.Results[at].FilePath)
		if st.Results[at].ID > st.NextID {
			st.NextID = st.Results[at].ID
		}
	}
	if len(st.Results) > maxResults {
		st.Results = st.Results[len(st.Results)-maxResults:]
	}
}

// replay 查找同一场战斗的已有记录: 优先 fightKey, 否则用 filePath。
func (st *state) replay(req uploadRequest) *fightRecord {
	var byPath *fightRecord
	for at := len(st.Results) - 1; at >= 0; at-- {
		row := &st.Results[at]
		if req.FightKey != "" && row.FightKey == req.FightKey {
			return row
		}
		if byPath == nil && row.FilePath == req.FilePath {
			byPath = row
		}
	}
	return byPath
}

// append 追加一条结果并返回落盘后的副本。
func (st *state) append(req uploadRequest, createdAt int64) fightRecord {
	st.NextID++
	row := fightRecord{
		ID:             st.NextID,
		RoleID:         req.RoleID,
		TargetID:       req.TargetID,
		RoleName:       req.RoleName,
		TargetName:     req.TargetName,
		RoleChannel:    req.RoleChannel,
		TargetChannel:  req.TargetChannel,
		RandomSeed:     req.RandomSeed,
		FightKey:       req.FightKey,
		Result:         req.Result,
		TotalFightTime: req.TotalFightTime,
		FilePath:       req.FilePath,
		Version:        req.Version,
		CreatedAt:      createdAt,
	}
	st.Results = append(st.Results, row)
	if len(st.Results) > maxResults {
		st.Results = st.Results[len(st.Results)-maxResults:]
	}
	return row
}

// sameFight 判断重放内容是否与已存记录一致; 不一致时拒绝覆盖。
func sameFight(row *fightRecord, req uploadRequest) bool {
	if row == nil {
		return false
	}
	return row.RoleID == req.RoleID &&
		row.TargetID == req.TargetID &&
		row.Result == req.Result &&
		row.FilePath == req.FilePath &&
		row.FightKey == req.FightKey
}
