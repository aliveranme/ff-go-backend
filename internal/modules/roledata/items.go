package roledata

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// itemContainer is one editable list of item stacks inside the document.
type itemContainer struct {
	list  []any
	write func([]any)
}

// itemStack is a recognised {"itemId": "...", "count": N} element.
type itemStack struct {
	itemID   string
	count    int64
	countKey string
	value    any // original count value, used to keep its JSON type
}

// ItemCount returns how many of itemID the role holds. Containers are searched
// in the order documented on the package; the first container holding the item
// determines the result, summing all of its stacks.
func (r *Role) ItemCount(itemID string) int64 {
	if itemID == "" {
		return 0
	}
	for _, container := range r.itemContainers() {
		total, found := countIn(container, itemID)
		if found {
			return total
		}
	}
	return 0
}

// AddItem grants count of itemID. Non-positive counts and unsupported item
// containers are ignored. Existing stacks are increased in place, preserving
// their unknown fields; otherwise a new stack is appended to the client's
// special box for auto-routed item types (毒药/制药材料 → medicinalBox,
// 淬炼/锻造材料 → smeltBox), falling back to the "items" array (created when
// absent) with the next id from "_ItemOnlyId" when available.
func (r *Role) AddItem(itemID string, count int64) {
	if itemID == "" || count <= 0 {
		return
	}
	for _, container := range r.itemContainers() {
		for _, element := range container.list {
			object, ok := element.(map[string]any)
			if !ok {
				continue
			}
			if id, _ := object["itemId"].(string); id != itemID {
				continue
			}
			stack, ok := stackOf(object)
			if !ok {
				continue
			}
			next, overflow := addInt64(stack.count, count)
			if overflow {
				next = math.MaxInt64
			}
			object[stack.countKey] = intNumber(stack.value, next)
			return
		}
	}

	target, ok := r.itemAddTargetFor(itemID)
	if !ok {
		return
	}
	item := map[string]any{
		"itemId": itemID,
		"count":  json.Number(strconv.FormatInt(count, 10)),
	}
	if nextID, ok := r.nextItemID(); ok {
		item["id"] = json.Number(strconv.FormatInt(nextID, 10))
		if nextID < math.MaxInt64 {
			r.SetInt("_ItemOnlyId", nextID+1)
		}
	}
	target.write(append(target.list, item))
}

// SpendItem removes count of itemID, returning the quantity left in the
// container it was taken from.
//
// It returns ErrInsufficientItem and changes nothing when the first container
// holding the item has less than count, and ErrUnsupportedShape when the
// document has item fields but no usable container.
func (r *Role) SpendItem(itemID string, count int64) (int64, error) {
	if itemID == "" {
		return 0, fmt.Errorf("roledata: empty item id: %w", ErrInvalidKey)
	}
	containers := r.itemContainers()
	if count <= 0 {
		if len(containers) == 0 {
			return 0, nil
		}
		for _, container := range containers {
			if total, found := countIn(container, itemID); found {
				return total, nil
			}
		}
		return 0, nil
	}

	if len(containers) == 0 {
		if r.hasItemField() {
			return 0, fmt.Errorf("roledata: no supported item container for %q: %w", itemID, ErrUnsupportedShape)
		}
		return 0, fmt.Errorf("roledata: spending %d of item %q: %w", count, itemID, ErrInsufficientItem)
	}

	for _, container := range containers {
		total, found := countIn(container, itemID)
		if !found {
			continue
		}
		if total < count {
			return 0, fmt.Errorf("roledata: spending %d of item %q (have %d): %w", count, itemID, total, ErrInsufficientItem)
		}

		remaining := count
		kept := make([]any, 0, len(container.list))
		for _, element := range container.list {
			object, ok := element.(map[string]any)
			if !ok {
				kept = append(kept, element)
				continue
			}
			stack, ok := stackOf(object)
			if !ok || stack.itemID != itemID {
				kept = append(kept, element)
				continue
			}
			taken := min(remaining, stack.count)
			remaining -= taken
			left := stack.count - taken
			if left == 0 {
				continue
			}
			object[stack.countKey] = intNumber(stack.value, left)
			kept = append(kept, element)
		}
		container.write(kept)
		return total - count, nil
	}

	return 0, fmt.Errorf("roledata: spending %d of item %q: %w", count, itemID, ErrInsufficientItem)
}

// itemContainers lists every supported item list in priority order.
func (r *Role) itemContainers() []itemContainer {
	var out []itemContainer
	appendField := func(key string) {
		value, ok := r.Doc[key]
		if !ok || value == nil {
			return
		}
		switch typed := value.(type) {
		case []any:
			list := typed
			out = append(out, itemContainer{
				list:  list,
				write: func(updated []any) { r.Doc[key] = updated },
			})
		case map[string]any:
			if key != "equips" && key != "storage" {
				return
			}
			for _, name := range sortedKeys(typed) {
				list, ok := typed[name].([]any)
				if !ok {
					continue
				}
				nested := typed
				field := name
				out = append(out, itemContainer{
					list:  list,
					write: func(updated []any) { nested[field] = updated },
				})
			}
		}
	}

	appendField("items")
	appendField("equips")
	appendField("ckitems")
	appendField("storage")
	// 客户端把毒药/制药材料放药囊、淬炼/锻造材料放冶炼箱、书页放书箱、
	// 招式残页放招式书箱、书籍放书匣、面具等放装饰箱、家园储物放 cwItems。
	// 这些容器同样承载物品堆叠，服务端计数与扣减必须能读到。
	for _, key := range []string{
		"medicinalBox", "smeltBox", "shuxiang", "zhaoShuXiang",
		"literaryBox", "decorative", "cwItems", "equipsBox",
	} {
		appendField(key)
	}
	return out
}

// itemAddTarget returns the "items" list, creating it when absent.
func (r *Role) itemAddTarget() (itemContainer, bool) {
	return r.arrayAddTarget("items")
}

// itemBoxFor 复刻客户端 Role_Item:changeItemCount 的自动分流：毒药/制药
// 材料进药囊，淬炼/锻造材料进冶炼箱 (按官方 Items.lua 的物品 id 前缀)。
func itemBoxFor(itemID string) string {
	switch {
	case strings.HasPrefix(itemID, "duyaoyc"),
		strings.HasPrefix(itemID, "poison") && hasDigitSuffix(itemID, len("poison")):
		return "medicinalBox"
	case strings.HasPrefix(itemID, "cuiliancailiao"),
		strings.HasPrefix(itemID, "cuilianruyi"),
		strings.HasPrefix(itemID, "duanzaocailiao"):
		return "smeltBox"
	}
	return ""
}

func hasDigitSuffix(text string, start int) bool {
	if len(text) <= start {
		return false
	}
	for _, r := range text[start:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (r *Role) itemAddTargetFor(itemID string) (itemContainer, bool) {
	if box := itemBoxFor(itemID); box != "" {
		if target, ok := r.arrayAddTarget(box); ok {
			return target, true
		}
	}
	return r.itemAddTarget()
}

func (r *Role) arrayAddTarget(key string) (itemContainer, bool) {
	r.ensureDoc()
	value, ok := r.Doc[key]
	if !ok || value == nil {
		r.Doc[key] = []any{}
		return itemContainer{
			list:  nil,
			write: func(updated []any) { r.Doc[key] = updated },
		}, true
	}
	list, ok := value.([]any)
	if !ok {
		return itemContainer{}, false
	}
	return itemContainer{
		list:  list,
		write: func(updated []any) { r.Doc[key] = updated },
	}, true
}

// hasItemField reports whether the document carries any item container field.
func (r *Role) hasItemField() bool {
	for _, key := range []string{
		"items", "equips", "ckitems", "storage",
		"medicinalBox", "smeltBox", "shuxiang", "zhaoShuXiang",
		"literaryBox", "decorative", "cwItems", "equipsBox",
	} {
		if value, ok := r.Doc[key]; ok && value != nil {
			return true
		}
	}
	return false
}

func (r *Role) nextItemID() (int64, bool) {
	value, ok := r.Doc["_ItemOnlyId"]
	if !ok {
		return 0, false
	}
	next, ok := asInt64(value)
	if !ok || next < 0 {
		return 0, false
	}
	return next, true
}

// countIn sums the stacks of itemID inside container and reports whether the
// item is present at all.
func countIn(container itemContainer, itemID string) (int64, bool) {
	var total int64
	found := false
	for _, element := range container.list {
		object, ok := element.(map[string]any)
		if !ok {
			continue
		}
		stack, ok := stackOf(object)
		if !ok || stack.itemID != itemID {
			continue
		}
		found = true
		if sum, overflow := addInt64(total, stack.count); overflow {
			total = math.MaxInt64
		} else {
			total = sum
		}
	}
	return total, found
}

// stackOf recognises an item stack. It accepts count or total, numbers or
// numeric strings, rejects negative quantities, and preserves the original
// value's JSON type for later writes.
func stackOf(object map[string]any) (itemStack, bool) {
	itemID, _ := object["itemId"].(string)
	if itemID == "" {
		return itemStack{}, false
	}
	for _, key := range []string{"count", "total"} {
		value, ok := object[key]
		if !ok {
			continue
		}
		count, ok := asInt64(value)
		if !ok || count < 0 {
			continue
		}
		return itemStack{itemID: itemID, count: count, countKey: key, value: value}, true
	}
	return itemStack{}, false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
