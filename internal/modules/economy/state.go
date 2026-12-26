package economy

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是背包/仓库存档在角色档里的字段名。与 fist 的 _fist 同一取舍:
// 服务端账放角色档的私有字段, 客户端上传存档不会带上它, 旧存档会把它
// 覆盖回上传时的快照 (doc.go 已记录)。
const stateKey = "_economy"

// fistStateKey 是拳脚/心神状态在角色档里的字段名 (fist.stateKey)。
// 心神回复道具的效果写这里, 与拳脚模块共用同一份服务端权威心神值。
const fistStateKey = "_fist"

// warehouseAck 是一次入库的幂等凭据, 绑定入库后的仓库版本。
type warehouseAck struct {
	Ver        int64 `json:"ver"`
	UpdateTime int64 `json:"updateTime"`
	Total      int64 `json:"total"`
}

// warehouseBox 是一个仓库的状态: 版本、内容与入库凭据。
type warehouseBox struct {
	Ver        int64                   `json:"ver"`
	UpdateTime int64                   `json:"updateTime"`
	Items      map[string]int64        `json:"items"`
	ItemInfo   map[string]string       `json:"itemInfo,omitempty"`
	Acks       map[string]warehouseAck `json:"acks,omitempty"`
}

// exchangeAck 是一次银票兑换的幂等结果。
type exchangeAck struct {
	Get  int64 `json:"get"`
	Next int64 `json:"next"`
	Cost int64 `json:"cost"`
	At   int64 `json:"at"`
}

// econState 是经济模块在角色档里的全部服务端状态。
type econState struct {
	Version         int64                    `json:"version"`
	BagLevel        int64                    `json:"bagLevel"`
	WarehouseLevel  int64                    `json:"warehouseLevel"`
	ArsenalLevel    int64                    `json:"arsenalLevel"`
	WeaponHoldLevel int64                    `json:"weaponholdLevel"`
	Warehouse       map[string]*warehouseBox `json:"warehouse,omitempty"`
	Exchanges       map[string]exchangeAck   `json:"exchangeAcks,omitempty"`
	// GuajiAwards 是师门挂机任务奖励 (add_currency_number addType=guajiTask)
	// 按 record_id 的幂等回执，随角色档一次原子保存（G3-49/G3-52）。
	GuajiAwards map[string]map[string]any `json:"guajiAwards,omitempty"`
}

// loadState 从角色档解出经济状态; 字段缺失时补默认值, JSON 损坏时报错,
// 避免把仓库内容静默清空。
func loadState(role *roledata.Role) (econState, error) {
	st := econState{}
	if raw := role.String(stateKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			return econState{}, fmt.Errorf("economy: decoding role state: %v: %w", err, roledata.ErrUnsupportedShape)
		}
	}
	st.normalize()
	return st, nil
}

// saveState 把状态写回角色档并递增内部版本。
func saveState(role *roledata.Role, st econState) error {
	st.Version++
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("economy: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *econState) normalize() {
	if st.Warehouse == nil {
		st.Warehouse = map[string]*warehouseBox{}
	}
	for name, box := range st.Warehouse {
		if box == nil {
			box = &warehouseBox{}
			st.Warehouse[name] = box
		}
		box.normalize()
	}
	if st.Exchanges == nil {
		st.Exchanges = map[string]exchangeAck{}
	}
	if st.GuajiAwards == nil {
		st.GuajiAwards = map[string]map[string]any{}
	}
}

func (box *warehouseBox) normalize() {
	if box.Ver <= 0 {
		box.Ver = 1
	}
	if box.Items == nil {
		box.Items = map[string]int64{}
	}
	if box.Acks == nil {
		box.Acks = map[string]warehouseAck{}
	}
}

// box 返回仓库, 不存在时按客户端初始状态创建 (ver=1)。
func (st *econState) box(name string) *warehouseBox {
	box := st.Warehouse[name]
	if box == nil {
		box = &warehouseBox{Ver: 1}
		st.Warehouse[name] = box
	}
	box.normalize()
	return box
}

// bumpDataVer 递增角色档 dataVer 并返回新值; 所有会改档的接口共用。
func bumpDataVer(role *roledata.Role) int64 {
	next := roleDataVer(role) + 1
	role.SetInt("dataVer", next)
	return next
}

// docValue 读取角色档某个顶层整数字段, 用于反查实际格数。
func docValue(role *roledata.Role, keys []string) (int64, bool) {
	for _, key := range keys {
		value, ok := role.Doc[key]
		if !ok || value == nil {
			continue
		}
		if number, ok := asRoleInt(value); ok {
			return number, true
		}
	}
	return 0, false
}

// currentBagLevel 以存档里的实际格数反查档位 (客户端按同一格数显示),
// 反查不到再退回状态字段, 最后退回最低档。
func currentBagLevel(role *roledata.Role, st *econState, kind *upgradeKind) int64 {
	docLevel, hasDoc := int64(0), false
	if space, ok := docValue(role, kind.spaceKey); ok {
		docLevel, hasDoc = spaceToLevel(kind.rows, space)
	}
	stateLevel := *kind.state(st)
	_, stateValid := kind.rows[stateLevel]

	switch {
	case hasDoc && stateValid:
		// 服务端升级后客户端存档还没回写格数时, 以更高的档位为准, 避免
		// 已经付过费的升级被旧存档判成降级。
		return max(docLevel, stateLevel)
	case hasDoc:
		return docLevel
	case stateValid:
		return stateLevel
	default:
		return minLevel(kind.rows)
	}
}

// bagCapacity 返回某类扩容当前档位的格数。
func bagCapacity(role *roledata.Role, st *econState, kind *upgradeKind) int64 {
	level := currentBagLevel(role, st, kind)
	row, ok := kind.rows[level]
	if !ok || row.BagCount <= 0 {
		return 30
	}
	return row.BagCount
}

// applyUseEffect 把使用效果写进角色档。count 只作用于心神回复;
// 属性 (改名卡) 是一次性设置。
func applyUseEffect(role *roledata.Role, effect useEffect, count int64) error {
	if effect.Mind > 0 && count > 0 {
		value := effect.Mind
		if count > math.MaxInt64/value {
			value = math.MaxInt64
		} else {
			value *= count
		}
		if err := addMindValue(role, value); err != nil {
			return err
		}
	}
	for key, value := range effect.Attributes {
		role.SetString(key, value)
	}
	return nil
}

// addMindValue 把心神回复写进 _fist.xsCurr。只改 xsCurr/xsInit/xsLast,
// 其余字段原样保留; 上限由拳脚模块读取时按 maxMindUpgrade 表夹紧。
func addMindValue(role *roledata.Role, amount int64) error {
	if amount <= 0 {
		return nil
	}
	fields := map[string]json.RawMessage{}
	if raw := role.String(fistStateKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return fmt.Errorf("economy: decoding fist state for mind recovery: %v: %w", err, roledata.ErrUnsupportedShape)
		}
	}

	current := int64(0)
	if raw, ok := fields["xsCurr"]; ok {
		_ = json.Unmarshal(raw, &current)
	}
	next, overflow := addInt64(current, amount)
	if overflow || next < 0 {
		next = math.MaxInt64
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("economy: encoding mind value: %w", err)
	}
	fields["xsCurr"] = encoded

	if _, ok := fields["xsInit"]; !ok {
		fields["xsInit"] = json.RawMessage("true")
	}
	if _, ok := fields["xsLast"]; !ok {
		now, err := json.Marshal(time.Now().Unix())
		if err != nil {
			return fmt.Errorf("economy: encoding mind timestamp: %w", err)
		}
		fields["xsLast"] = now
	}

	raw, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("economy: encoding fist state: %w", err)
	}
	role.SetString(fistStateKey, string(raw))
	return nil
}

// asRoleInt 把角色档里的 JSON 数值转成整数 (json.Number/float64/字符串)。
func asRoleInt(value any) (int64, bool) {
	return toInt64(value)
}
