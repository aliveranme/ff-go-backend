package shop

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

var (
	// ErrInvalidRequest 表示请求形状/数值不合法 (官方 errcode 1)。
	ErrInvalidRequest = errors.New("shop: invalid request")
	// ErrInsufficientCurrency 表示余额不足; 包装后的错误里带币种和缺口。
	ErrInsufficientCurrency = errors.New("shop: insufficient currency")
	// ErrOutOfStock 表示货架库存已售罄。
	ErrOutOfStock = errors.New("shop: out of stock")
	// ErrPurchaseLimit 表示已达购买次数上限。
	ErrPurchaseLimit = errors.New("shop: purchase limit reached")
	// ErrUnknownItem 表示商品不在本店货架/目录里。
	ErrUnknownItem = errors.New("shop: unknown goods")
	// ErrNotUnlocked 表示官方解锁条件 (累计佳绩/昌盛度) 未达。
	ErrNotUnlocked = errors.New("shop: unlock condition not met")
	// ErrAlreadyOwned 表示该虚拟商品已经拥有。
	ErrAlreadyOwned = errors.New("shop: already owned")
	// ErrWeaponBuried 表示当前土堆已经埋藏过一把兵器 (官方 type=1 限一把)。
	ErrWeaponBuried = errors.New("shop: weapon already buried")
)

// errReplay 是 roledata.Update 回调里的控制流: 命中收据时中止写入并回放上次应答。
var errReplay = errors.New("shop: replay cached receipt")

// roleState 是角色档里服务端私有账 `_shop` 的视图。
//
// 所有限购/库存/货架/订单/收据都与客户端的货币、物品写在同一个角色档里,
// 因此一次购买在 roledata.Update 内是原子的: 校验、扣款、发货、计数一起落盘,
// 任意一步失败都不会留下半成品。
type roleState struct {
	role *roledata.Role
	root map[string]any
}

func stateOf(role *roledata.Role) *roleState {
	root, _ := role.Doc[stateKey].(map[string]any)
	if root == nil {
		root = make(map[string]any)
		role.Doc[stateKey] = root
	}
	return &roleState{role: role, root: root}
}

const (
	stateKey       = "_shop"
	maxReceipts    = 64
	maxOrders      = 32
	maxDevoteOrder = 200
)

// mapAt 返回 root[key] 的对象, 不存在时创建。
func mapAt(root map[string]any, key string) map[string]any {
	if child, ok := root[key].(map[string]any); ok {
		return child
	}
	child := make(map[string]any)
	root[key] = child
	return child
}

// listAt 返回 root[key] 的数组, 不存在时创建。
func listAt(root map[string]any, key string) []any {
	if list, ok := root[key].([]any); ok {
		return list
	}
	list := make([]any, 0)
	root[key] = list
	return list
}

func (s *roleState) sub(key string) map[string]any { return mapAt(s.root, key) }

// appendWeapon 记一座剑冢/土堆, 只保留最近 maxWeapons 座。
func (s *roleState) appendWeapon(entry map[string]any) {
	const maxWeapons = 64
	weapons := append(listAt(s.root, "weapons"), entry)
	if len(weapons) > maxWeapons {
		weapons = weapons[len(weapons)-maxWeapons:]
	}
	s.root["weapons"] = weapons
}

func (s *roleState) nextSeq() int64 {
	next := intAt(s.root, "seq") + 1
	s.root["seq"] = next
	return next
}

// ---- 收据 (幂等回执) ----

func (s *roleState) receipt(key string) (map[string]any, bool) {
	if key == "" {
		return nil, false
	}
	receipts := mapAt(s.root, "receipts")
	entry, ok := receipts[key].(map[string]any)
	if !ok {
		return nil, false
	}
	payload, ok := entry["payload"].(map[string]any)
	if !ok {
		return nil, false
	}
	return payload, true
}

func (s *roleState) putReceipt(key, endpoint string, payload map[string]any, now int64) {
	if key == "" {
		return
	}
	receipts := mapAt(s.root, "receipts")
	receipts[key] = map[string]any{
		"endpoint": endpoint,
		"payload":  payload,
		"at":       now,
	}
	if len(receipts) <= maxReceipts {
		return
	}
	oldestKey := ""
	var oldest int64
	for candidate, raw := range receipts {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		at := intAt(entry, "at")
		if oldestKey == "" || at < oldest {
			oldestKey, oldest = candidate, at
		}
	}
	if oldestKey != "" {
		delete(receipts, oldestKey)
	}
}

// ---- 限购计数 ----

func (s *roleState) used(limitKey string) int64 {
	return intAt(s.sub("limits"), limitKey)
}

func (s *roleState) addUsed(limitKey string, delta int64) {
	limits := s.sub("limits")
	limits[limitKey] = intAt(limits, limitKey) + delta
}

// ---- 货架 ----

// shelf 是某个作用域在当前周期里的货架快照。
type shelf struct {
	Keys   []string
	Stocks map[string]int64
	node   map[string]any
}

// pruneShelves 丢掉别的周期的货架节点, 并把同类节点限制在 12 个以内,
// 避免刷新次数长期累积把角色档撑大。
func pruneShelves(root map[string]any, keepKey, period string) {
	shelves, ok := root["shelves"].(map[string]any)
	if !ok {
		return
	}
	for key, raw := range shelves {
		if key == keepKey {
			continue
		}
		node, ok := raw.(map[string]any)
		if !ok || asString(node["period"]) != period {
			delete(shelves, key)
		}
	}
	const maxShelves = 12
	for len(shelves) > maxShelves {
		oldest := ""
		for key := range shelves {
			if key == keepKey {
				continue
			}
			if oldest == "" || key < oldest {
				oldest = key
			}
		}
		if oldest == "" {
			break
		}
		delete(shelves, oldest)
	}
}

// shelf 返回 key 对应的货架; 不存在时用 pick 生成并落盘。
func (s *roleState) shelf(key, period string, pool []string, n, rotate int) shelf {
	node := mapAt(s.sub("shelves"), key)
	keys := stringList(node["keys"])
	stocks := intMap(node["stocks"])
	if len(keys) == 0 || len(stocks) == 0 {
		pruneShelves(s.root, key, period)
		keys = pickKeys(key, pool, n, rotate)
		stocks = make(map[string]int64, len(keys))
		for _, key := range keys {
			stocks[key] = 1
		}
		node["keys"] = toAnyList(keys)
		node["stocks"] = toAnyMap(stocks)
		node["period"] = period
	}
	return shelf{Keys: keys, Stocks: stocks, node: node}
}

func (sh shelf) setStock(itemID string, remaining int64) {
	if sh.Stocks == nil {
		return
	}
	sh.Stocks[itemID] = remaining
	sh.node["stocks"] = toAnyMap(sh.Stocks)
}

func (sh shelf) takeStock(itemID string) bool {
	if sh.Stocks == nil {
		return false
	}
	if left, ok := sh.Stocks[itemID]; ok && left <= 0 {
		return false
	}
	sh.setStock(itemID, sh.Stocks[itemID]-1)
	return true
}

// ---- 订单 ----

func (s *roleState) putOrder(orderID, orderType string, now int64, extra map[string]any) {
	orders := s.sub("orders")
	order := map[string]any{"type": orderType, "at": now, "status": "open"}
	for key, value := range extra {
		order[key] = value
	}
	orders[orderID] = order
	if len(orders) <= maxOrders {
		return
	}
	oldestID := ""
	var oldest int64
	for candidate, raw := range orders {
		entry, _ := raw.(map[string]any)
		at := intAt(entry, "at")
		if oldestID == "" || at < oldest {
			oldestID, oldest = candidate, at
		}
	}
	if oldestID != "" {
		delete(orders, oldestID)
	}
}

func (s *roleState) order(orderID string) (map[string]any, bool) {
	order, ok := s.sub("orders")[orderID].(map[string]any)
	return order, ok
}

func (s *roleState) dropOrder(orderID string) {
	delete(s.sub("orders"), orderID)
}

// ---- privilege (名士/雅士到期时间) ----

func (s *roleState) privilegeUntil(kind string) int64 {
	return intAt(s.sub("privilege"), kind+"_expired_time")
}

func (s *roleState) setPrivilegeUntil(kind string, until int64) {
	s.sub("privilege")[kind+"_expired_time"] = until
}

// ---- 数值 / 类型转换 ----

func intAt(object map[string]any, key string) int64 {
	value, _ := numberAt(object, key)
	return value
}

func numberAt(object map[string]any, key string) (int64, bool) {
	if object == nil {
		return 0, false
	}
	return toInt64(object[key])
}

func toInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case float64:
		return int64(v), true
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, true
		}
		f, err := v.Float64()
		if err != nil {
			return 0, false
		}
		return int64(f), true
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func stringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, entry := range list {
		if text := asString(entry); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func intMap(value any) map[string]int64 {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]int64, len(raw))
	for key, entry := range raw {
		if number, ok := toInt64(entry); ok {
			out[key] = number
		}
	}
	return out
}

func toAnyList(values []string) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

func toAnyMap(values map[string]int64) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// ---- 时间: 05:00 游戏日 / 周一 05:00 游戏周 ----

// gameDay 返回 05:00 分界的游戏日 (YYYYMMDD), 与官方 gametime 口径一致。
func gameDay(now time.Time) string {
	shifted := now.Add(-5 * time.Hour)
	return shifted.Format("20060102")
}

// gameWeek 返回周一 05:00 分界的游戏周 (周一的日期)。
func gameWeek(now time.Time) string {
	shifted := now.Add(-5 * time.Hour)
	offset := (int(shifted.Weekday()) + 6) % 7 // Monday=0
	monday := shifted.AddDate(0, 0, -offset)
	return monday.Format("20060102")
}

// pickKeys 是确定性抽签: 同一 seed 永远同一批, 进程重启也不变 (不用 math/rand)。
func pickKeys(seed string, pool []string, n, rotate int) []string {
	if n <= 0 || len(pool) == 0 {
		return nil
	}
	if n >= len(pool) {
		out := make([]string, len(pool))
		copy(out, pool)
		return out
	}
	start := int(hash64(seed) % uint64(len(pool)))
	step := len(pool) / n
	if step < 1 {
		step = 1
	}
	out := make([]string, 0, n)
	seen := make(map[string]struct{}, n)
	index := (start + rotate*step) % len(pool)
	for guard := 0; len(out) < n && guard < len(pool)*4; guard++ {
		candidate := pool[index%len(pool)]
		if _, exists := seen[candidate]; !exists {
			seen[candidate] = struct{}{}
			out = append(out, candidate)
		}
		index += step
	}
	for _, candidate := range pool {
		if len(out) >= n {
			break
		}
		if _, exists := seen[candidate]; !exists {
			seen[candidate] = struct{}{}
			out = append(out, candidate)
		}
	}
	return out
}

func hash64(text string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	hash := uint64(offset64)
	for _, b := range []byte(text) {
		hash ^= uint64(b)
		hash *= prime64
	}
	return hash
}

// newRequestKey 给没有客户端交易号的接口生成一次性幂等键。
//
// 客户端重试时不会带同一个键 (也没有可用的业务号), 因此这些接口的
// "重复请求不重复扣款" 只能靠客户端交易号; 这是已知缺口, 见 doc.go。
func newRequestKey() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("shop: generating request key: %w", err)
	}
	return "auto:" + hex.EncodeToString(buf[:]), nil
}
