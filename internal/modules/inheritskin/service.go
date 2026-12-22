package inheritskin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// MailRewards 是邮箱模块的只读依赖: 判断是否还有未领取附件。
//
// 官方 RoleController::checkCanInherit 用 EmailSystem::checkHasUnreceivedEmail
// 拦住「江湖邮驿中有附件未领取」的玩家 (errcode 7/8)。依赖为空时跳过该项。
type MailRewards interface {
	RewardsList(ctx context.Context, accountID string, userID int64) (mailbox.Rewards, error)
}

// Service 是传承/换皮/洗点/自创武学补充/武学记录/地宫古迹任务的领域入口。
type Service struct {
	roles   *roledata.Service
	ledger  *wallet.Ledger
	saves   *saves.Store
	mail    MailRewards
	counter *dataver.Counter
	store   *Store
	content *Content
	now     func() time.Time
	log     *slog.Logger
	locks   keyedLocks
}

// newService 构造领域服务; 依赖不完整的服务不会注册路由。
func newService(roles *roledata.Service, ledger *wallet.Ledger, savesStore *saves.Store,
	mail MailRewards, counter *dataver.Counter, store *Store, content *Content,
	log *slog.Logger, now func() time.Time) *Service {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	if counter == nil {
		counter = dataver.New(1)
	}
	return &Service{
		roles:   roles,
		ledger:  ledger,
		saves:   savesStore,
		mail:    mail,
		counter: counter,
		store:   store,
		content: content,
		now:     now,
		log:     log,
	}
}

// ready 报告服务是否能对外提供接口。
func (s *Service) ready() bool {
	return s != nil && s.roles != nil && s.ledger != nil && s.store.ready() && s.content != nil
}

// nextDataVer 返回本次动作的 dataVer。
func (s *Service) nextDataVer() int64 { return s.counter.Next() }

// unix 返回当前秒级时间戳。
func (s *Service) unix() int64 { return s.now().Unix() }

// loadRole 读取角色档, 把「没有存档」翻成官方 errcode 1。
func (s *Service) loadRole(ctx context.Context, accountID string, userID int64) (*roledata.Role, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil, fail("角色存档不存在")
		}
		return nil, fmt.Errorf("inheritskin: loading role %q/%d: %w", accountID, userID, err)
	}
	return role, nil
}

// updateRole 在角色锁内更新角色档。
func (s *Service) updateRole(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role) error) error {
	if err := s.roles.Update(ctx, accountID, userID, fn); err != nil {
		if business, ok := asBusiness(err); ok {
			return business
		}
		if errors.Is(err, roledata.ErrNotFound) {
			return fail("角色存档不存在")
		}
		return err
	}
	return nil
}

// keyedLocks 按账号串行化跨表动作 (皮肤购买、传承开/结), 不阻塞其它账号。
type keyedLocks struct {
	mu      sync.Mutex
	entries map[string]*lockEntry
}

type lockEntry struct {
	mu   sync.Mutex
	refs int
}

func (l *keyedLocks) lock(key string) func() {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[string]*lockEntry)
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

// heirSlot 返回当前使用中的存档位; 没有记录时 0 (由存档模块挑空位)。
func (s *Service) heirSlot(ctx context.Context, accountID string) int {
	if s.saves == nil {
		return 0
	}
	slots, err := s.saves.ListSlots(ctx, accountID)
	if err != nil {
		s.log.Warn("inheritskin: listing save slots", "account", accountID, "err", err)
		return 0
	}
	for _, slot := range slots {
		if slot.Active {
			return slot.SlotIndex
		}
	}
	return 0
}
