package intelligence

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey 是本模块在角色档里的字段名。官方把当日情报放在 Redis hash
	// fzjh:daily_intelligence (按 uid 一个字段, 当天 23:59:59 过期), 把已购买
	// 记录放在 tbl_new_user_intelligence; 本服按角色合并进存档的 _intelligence,
	// 与 roledata.Update 同一次写入, 不开新 SQL 表。
	stateKey = "_intelligence"

	// stateVersion 是 _intelligence 的结构版本; 更高版本拒绝读写。
	stateVersion int64 = 1

	// dayLayout 复现官方 Redis 到期口径 date("Y-m-d 23:59:59") 的日界:
	// 服务器本地日历日的 00:00 换日, 与 05:00 刷新的玩法日无关。
	dayLayout = "2006-01-02"

	// rowIntelligence / rowTechnique 对应官方 intelligence_type:
	// 0 = 情报信息, 1 = 技巧信息 (江湖秘辛)。
	rowIntelligence int64 = 0
	rowTechnique    int64 = 1
)

// dailyItem 是当日情报列表的一条 {id, is_read}, 与客户端
// IntelligencePresenter:listSort 读取的形状一致。
type dailyItem struct {
	ID   string `json:"id"`
	Read bool   `json:"is_read,omitempty"`
}

// daily 复现当日 Redis 值: 上传后待购买, 购买后 is_buy=1。
type daily struct {
	Uploaded     bool  `json:"uploaded,omitempty"`
	Bought       bool  `json:"bought,omitempty"`
	TemplateID   int64 `json:"template_id,omitempty"`
	CurrencyType int64 `json:"currency_type,omitempty"`
	Price        int64 `json:"price,omitempty"`
	// Intelligence 是按上传顺序保存的情报 id (官方以 id 为数组键)。
	Intelligence []dailyItem `json:"intelligence,omitempty"`
	// Techniques 是本次上传的技巧类 id (官方 technique_list 只存裸 id)。
	Techniques []string `json:"techniques,omitempty"`
	// Sequence 是当天的上传批次; 元宝扣款的幂等键带上它, 使
	// "删掉当日缓存后重新购买" 能真正再扣一次, 而响应丢失后的重试不会重复扣款。
	Sequence int64 `json:"sequence,omitempty"`
}

// purchase 是 tbl_new_user_intelligence 的一行。
type purchase struct {
	ID   string `json:"id"`
	Type int64  `json:"type"`
	Read bool   `json:"read,omitempty"`
}

// state 是 _intelligence 的完整结构。
type state struct {
	Version   int64      `json:"version"`
	Day       string     `json:"day,omitempty"`
	Daily     daily      `json:"daily,omitempty"`
	Purchased []purchase `json:"purchased,omitempty"`
}

// loadState 读取角色档状态, 并做当日换日: 官方 Redis 过期后当日情报消失,
// 已购买记录 (数据库行) 保留。
func loadState(role *roledata.Role, now time.Time) (*state, error) {
	st := &state{Version: stateVersion}
	if raw := strings.TrimSpace(role.String(stateKey)); raw != "" {
		if err := json.Unmarshal([]byte(raw), st); err != nil {
			return nil, fmt.Errorf("intelligence: decoding role state: %w", ErrCorruptState)
		}
		if st.Version > stateVersion {
			return nil, fmt.Errorf("intelligence: unsupported state version %d: %w", st.Version, ErrCorruptState)
		}
	}
	st.Version = stateVersion
	st.normalize()
	st.rollDay(now)
	return st, nil
}

// saveState 把状态写回角色档; 落盘由 roledata.Update 统一负责。
func saveState(role *roledata.Role, st *state) error {
	st.Version = stateVersion
	st.normalize()
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("intelligence: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

// rollDay 在跨日时丢弃当日情报, 保留已购买记录。
func (st *state) rollDay(now time.Time) {
	today := now.Format(dayLayout)
	if st.Day == today {
		return
	}
	sequence := st.Daily.Sequence
	st.Day = today
	st.Daily = daily{Sequence: sequence}
}

func (st *state) normalize() {
	if st.Daily.CurrencyType < 0 {
		st.Daily.CurrencyType = 0
	}
	if st.Daily.Price < 0 {
		st.Daily.Price = 0
	}
	if st.Daily.Sequence < 0 {
		st.Daily.Sequence = 0
	}
	st.Daily.Intelligence = dedupeItems(st.Daily.Intelligence)
	st.Daily.Techniques = dedupeIDs(st.Daily.Techniques)
	st.Purchased = dedupePurchases(st.Purchased)
}

func dedupeItems(items []dailyItem) []dailyItem {
	out := make([]dailyItem, 0, len(items))
	index := make(map[string]int, len(items))
	for _, item := range items {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" {
			continue
		}
		if at, ok := index[item.ID]; ok {
			if item.Read {
				out[at].Read = true
			}
			continue
		}
		index[item.ID] = len(out)
		out = append(out, item)
	}
	return out
}

func dedupeIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func dedupePurchases(rows []purchase) []purchase {
	out := make([]purchase, 0, len(rows))
	index := make(map[string]int, len(rows))
	for _, row := range rows {
		row.ID = strings.TrimSpace(row.ID)
		if row.ID == "" {
			continue
		}
		if row.Type != rowTechnique {
			row.Type = rowIntelligence
		}
		key := purchaseKey(row.Type, row.ID)
		if at, ok := index[key]; ok {
			if row.Read {
				out[at].Read = true
			}
			continue
		}
		index[key] = len(out)
		out = append(out, row)
	}
	return out
}

func purchaseKey(kind int64, id string) string {
	return fmt.Sprintf("%d\x00%s", kind, id)
}

// normalizeID 只去掉客户端可能带上的空白, 不改 id 本身 (客户端按
// tostring(id) 查配置表)。
func normalizeID(id string) string { return strings.TrimSpace(id) }

// insertPurchases 复现官方 INSERT IGNORE: 已存在的行保持原 is_read。
func (st *state) insertPurchases(rows []purchase) {
	index := make(map[string]int, len(st.Purchased))
	for at, row := range st.Purchased {
		index[purchaseKey(row.Type, row.ID)] = at
	}
	for _, row := range rows {
		row.ID = strings.TrimSpace(row.ID)
		if row.ID == "" {
			continue
		}
		if row.Type != rowTechnique {
			row.Type = rowIntelligence
		}
		key := purchaseKey(row.Type, row.ID)
		if at, ok := index[key]; ok {
			if row.Read {
				st.Purchased[at].Read = true
			}
			continue
		}
		index[key] = len(st.Purchased)
		st.Purchased = append(st.Purchased, row)
	}
}

// purchasedIndex 返回任意类型下该 id 的行下标; 官方 getIntelligence 不看
// intelligence_type, 所以阅读/存在性判断同样不区分。
func (st *state) purchasedIndex(id string) int {
	id = strings.TrimSpace(id)
	for at, row := range st.Purchased {
		if row.ID == id {
			return at
		}
	}
	return -1
}

// purchasedByType 返回某类型的行下标。
func (st *state) purchasedByType(kind int64, id string) int {
	id = strings.TrimSpace(id)
	for at, row := range st.Purchased {
		if row.Type == kind && row.ID == id {
			return at
		}
	}
	return -1
}

// markPurchasedRead 复现官方 updateUserIntelligence 只按 intelligence_id 更新,
// 同一 id 的所有行一起置为已读。
func (st *state) markPurchasedRead(id string) {
	id = strings.TrimSpace(id)
	for at := range st.Purchased {
		if st.Purchased[at].ID == id {
			st.Purchased[at].Read = true
		}
	}
}

// deletePurchasedType 删除某类型的全部行, 返回删除条数 (官方 DELETE 会真的删行)。
func (st *state) deletePurchasedType(kind int64) int {
	kept := make([]purchase, 0, len(st.Purchased))
	for _, row := range st.Purchased {
		if row.Type != kind {
			kept = append(kept, row)
		}
	}
	deleted := len(st.Purchased) - len(kept)
	st.Purchased = kept
	return deleted
}

// purchasedIDs 返回某类型已购买 id 列表, 顺序是购买先后。
func (st *state) purchasedIDs(kind int64) []any {
	out := make([]any, 0, len(st.Purchased))
	for _, row := range st.Purchased {
		if row.Type == kind {
			out = append(out, row.ID)
		}
	}
	return out
}

// itemsPayload 输出客户端读的 [{id, is_read}]; is_read 是数字 0/1。
func itemsPayload(items []dailyItem) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"id": item.ID, "is_read": readFlag(item.Read)})
	}
	return out
}

func itemsFromIDs(ids []string) []dailyItem {
	out := make([]dailyItem, 0, len(ids))
	for _, id := range ids {
		out = append(out, dailyItem{ID: id})
	}
	return out
}

func readFlag(read bool) int64 {
	if read {
		return 1
	}
	return 0
}
