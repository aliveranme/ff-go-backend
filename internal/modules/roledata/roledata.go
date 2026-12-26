// Package roledata reads and writes the client's role document (the save file)
// on top of the saves module.
//
// # Document shape
//
// A role document is either a bare JSON object or an array whose first element
// is the role object; any further array elements are opaque tail data that is
// preserved verbatim across updates:
//
//	{"userid":42,"money":100,"items":[...]}
//	[{"userid":42,"money":100,"items":[...]},{"client":"tail"}]
//
// Documents are decoded with json.Decoder.UseNumber, so every number stays a
// json.Number and large integers round-trip exactly. Unknown fields, nested
// objects, and array tail elements are never normalised or dropped. Object key
// order is not preserved (it carries no meaning here).
//
// # Item shapes
//
// Item helpers understand the shapes seen in official client saves. Each entry
// is an object with a string itemId and a numeric quantity:
//
//	{"itemId":"dingzhiwan","count":2,"id":26}
//	{"itemId":"herb","count":"3"}                  // numeric strings accepted
//	{"itemId":"gem","total":1,"web_id":"1"}        // storage entries use total
//
// Supported containers, searched in this order:
//
//   - the "items" array
//   - an "equips" array, or an "equips" object whose values are arrays
//   - a "ckitems" array
//   - a "storage" object whose values are arrays (entries may use count or total)
//   - the client's special boxes: "medicinalBox" (毒药/制药材料),
//     "smeltBox" (淬炼/锻造材料), "shuxiang" (书页/武学秘宝),
//     "zhaoShuXiang" (秘籍残页), "literaryBox" (书籍), "decorative" (面具等),
//     "cwItems" (家园储物箱), and "equipsBox" (装备箱)
//
// AddItem 新建堆叠时按客户端 changeItemCount 的规则分流：duyaoyc*/poison<数字>
// 进 medicinalBox，cuilian|duanzaocailiao* 与 cuilianruyi 进 smeltBox，其余进
// items；已有堆叠优先原位累加。
//
// Entries in other shapes are ignored, and containers of an unsupported type
// (for example an object where a list is expected) never panic: read helpers
// skip them, AddItem is a no-op, and SpendItem reports ErrUnsupportedShape when
// no usable container exists. Helpers work on the first container that holds
// the item; quantities are not combined across containers.
package roledata

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

var (
	// ErrNotFound reports that the account/user has no role save yet.
	ErrNotFound = errors.New("roledata: role save not found")
	// ErrInsufficientCurrency reports that a spend would make a balance negative.
	ErrInsufficientCurrency = errors.New("roledata: insufficient currency")
	// ErrInsufficientItem reports that the role does not hold enough of an item.
	ErrInsufficientItem = errors.New("roledata: insufficient item")
	// ErrUnsupportedShape reports that a document or item container uses a shape
	// this package cannot edit safely.
	ErrUnsupportedShape = errors.New("roledata: unsupported document shape")
	// ErrInvalidKey reports an empty currency or item name.
	ErrInvalidKey = errors.New("roledata: invalid key")
)

// Role is one account's character document.
type Role struct {
	AccountID string
	UserID    int64
	// Doc is the first array element (or the whole bare object). Mutations are
	// persisted by Service.Update.
	Doc map[string]any

	isArray   bool
	tail      []any
	roleID    string
	slotIndex int
}

// Service loads, mutates, and stores role documents.
type Service struct {
	store *saves.Store
	locks keyedLocks
}

// New returns a service backed by store.
func New(store *saves.Store) *Service {
	return &Service{store: store}
}

// Lock 获取某个角色（accountID+userID）的写锁，返回解锁函数。与 Update /
// InTransaction 共用同一把 keyed lock，供存档上传等外部写路径与业务写串行化。
func (s *Service) Lock(accountID string, userID int64) func() {
	return s.locks.lock(lockKey{accountID: accountID, userID: userID})
}

// Load reads the role document for accountID/userID.
//
// It returns an error wrapping ErrNotFound when the account has no save.
func (s *Service) Load(ctx context.Context, accountID string, userID int64) (*Role, error) {
	saved, err := s.store.GetRoleSave(ctx, accountID, userID)
	if errors.Is(err, saves.ErrNoSave) {
		return nil, fmt.Errorf("roledata: loading role %q/%d: %w", accountID, userID, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("roledata: loading role %q/%d: %w", accountID, userID, err)
	}

	return decodeSavedRole(saved)
}

// Update loads the role, applies fn, and stores the result. Updates for the
// same (accountID, userID) are serialised, so concurrent callers cannot lose
// each other's writes. When fn returns an error nothing is written.
func (s *Service) Update(ctx context.Context, accountID string, userID int64, fn func(*Role) error) error {
	if fn == nil {
		return errors.New("roledata: nil update function")
	}

	unlock := s.locks.lock(lockKey{accountID: accountID, userID: userID})
	defer unlock()

	role, err := s.Load(ctx, accountID, userID)
	if err != nil {
		return err
	}
	if err := fn(role); err != nil {
		return fmt.Errorf("roledata: updating role %q/%d: %w", accountID, userID, err)
	}
	document, err := role.encode()
	if err != nil {
		return fmt.Errorf("roledata: encoding role %q/%d: %w", accountID, userID, err)
	}
	saved := saves.RoleSave{
		AccountID: accountID,
		RoleID:    role.roleID,
		UserID:    userID,
		SlotIndex: role.slotIndex,
		Document:  document,
	}
	if err := s.store.PutRoleSave(ctx, saved); err != nil {
		return fmt.Errorf("roledata: saving role %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// keyedLocks serialises work per role without keeping process-wide locks
// during database I/O. Entries are reference counted and removed when unused.
type keyedLocks struct {
	mu      sync.Mutex
	entries map[lockKey]*lockEntry
}

type lockKey struct {
	accountID string
	userID    int64
}

type lockEntry struct {
	mu   sync.Mutex
	refs int
}

func (l *keyedLocks) lock(key lockKey) func() {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[lockKey]*lockEntry)
	}
	entry, ok := l.entries[key]
	if !ok {
		entry = &lockEntry{}
		l.entries[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()

		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.entries, key)
		}
		l.mu.Unlock()
	}
}
