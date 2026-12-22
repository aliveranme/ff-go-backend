package lucky

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// businessError 是官方 errcode + errmsg 的领域错误。
type businessError struct {
	code    int
	message string
}

func (e *businessError) Error() string { return e.message }

// fail 构造 errcode 1 的业务错误。
func fail(format string, args ...any) error {
	return &businessError{code: 1, message: fmt.Sprintf(format, args...)}
}

// reason 取出业务错误里的 errcode 与文案。
func reason(err error) (int, string) {
	var business *businessError
	if errors.As(err, &business) {
		return business.code, business.message
	}
	return 1, "活动数据异常"
}

// Service 是「江湖好运来」礼盒的领域入口。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	counter *dataver.Counter

	locks keyedLocks
}

// NewService 构造服务; roles/economy/counter 必须非空。
func NewService(roles *roledata.Service, economySvc *economy.Service, counter *dataver.Counter) (*Service, error) {
	if roles == nil || economySvc == nil || counter == nil {
		return nil, errors.New("lucky: roles, economy and dataver counter are required")
	}
	return &Service{roles: roles, economy: economySvc, counter: counter}, nil
}

// dataVer 返回下一个 dataVer。
func (s *Service) dataVer() int64 { return s.counter.Next() }

// lock 串行化同一角色的礼盒流程 (读状态 → 扣费 → 写状态)。
func (s *Service) lock(accountID string, userID int64) func() {
	return s.locks.lock(lockKey{accountID: accountID, userID: userID})
}

// load 读取角色与 _lucky 状态。
func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, state{}, fmt.Errorf("lucky: loading role %q/%d: %w", accountID, userID, err)
	}
	return role, loadState(role), nil
}

// mutate 在 roledata.Update 内修改 _lucky 状态。
func (s *Service) mutate(ctx context.Context, accountID string, userID int64, fn func(*state) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if err := fn(&st); err != nil {
			return err
		}
		return saveState(role, st)
	})
	if err != nil {
		return fmt.Errorf("lucky: updating role %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// balance 读取一个币种余额。
func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	view, err := s.economy.CurrencyView(ctx, accountID, userID, currency)
	if err != nil {
		return 0, fmt.Errorf("lucky: reading %q balance: %w", currency, err)
	}
	return view.Number, nil
}

// spend 扣减一个币种; 余额不足时返回业务错误。
func (s *Service) spend(ctx context.Context, accountID string, userID int64, currency string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: currency, Amount: amount}}, ""); err != nil {
		return fmt.Errorf("lucky: spending %s: %w", currency, err)
	}
	return nil
}

// refund 在状态写入失败时退回已扣的币种 (尽力而为, 错误只记录在调用方)。
func (s *Service) refund(ctx context.Context, accountID string, userID int64, currency string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	_, err := s.economy.GrantCurrencies(ctx, accountID, userID,
		[]economy.CurrencyDelta{{Currency: currency, Amount: amount}})
	return err
}

// getLuckyPoint 复现 LuckyDrawController::getLuckyPoint → getLuckyData。
func (s *Service) getLuckyPoint(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	yuanbao, err := s.balance(ctx, c.account, c.userID, yuanbaoCurrency)
	if err != nil {
		return nil, err
	}
	points, err := s.balance(ctx, c.account, c.userID, luckyPointCurrency)
	if err != nil {
		return nil, err
	}
	return panel(yuanbao, points, st.used(boxLuckyPoint), st.used(boxYuanbao)), nil
}

// buyBox 复现 LuckyDrawController::buyLuckyBox:
// 先判参数与价格, 再判余额, 最后判活动期兑换上限, 然后扣费并累加次数。
// 官方的礼盒只是消耗货币, 不发放任何道具。
func (s *Service) buyBox(ctx context.Context, c *call) (any, error) {
	kind, typeOK := c.stringParam("type")
	num, numOK := c.intParam("num")
	if !typeOK || !numOK {
		return nil, invalidParam()
	}
	cost, limit, ok := boxCost(kind, num)
	if !ok {
		return nil, wrongNum()
	}

	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}

	currency := luckyPointCurrency
	if kind == boxYuanbao {
		currency = yuanbaoCurrency
	}
	balance, err := s.balance(ctx, c.account, c.userID, currency)
	if err != nil {
		return nil, err
	}
	if balance < cost {
		if kind == boxLuckyPoint {
			return nil, fail("积分不足")
		}
		return nil, fail("元宝不足")
	}
	if st.used(kind)+num > limit || st.used(kind) >= limit {
		return nil, boxLimitReached()
	}

	if err := s.spend(ctx, c.account, c.userID, currency, cost); err != nil {
		return nil, fail("兑换礼盒失败")
	}
	if err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		st.addUsed(kind, num)
		return nil
	}); err != nil {
		if refundErr := s.refund(ctx, c.account, c.userID, currency, cost); refundErr != nil {
			return nil, fmt.Errorf("lucky: refunding %s after state failure: %w", currency, refundErr)
		}
		return nil, err
	}

	_, st, err = s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	yuanbao, err := s.balance(ctx, c.account, c.userID, yuanbaoCurrency)
	if err != nil {
		return nil, err
	}
	points, err := s.balance(ctx, c.account, c.userID, luckyPointCurrency)
	if err != nil {
		return nil, err
	}
	body := panel(yuanbao, points, st.used(boxLuckyPoint), st.used(boxYuanbao))
	body["dataVer"] = s.dataVer()
	return body, nil
}

// delMoneyCeiling 复现 LuckyDrawController::delMoney: 删除累计充值额度与领奖标记。
// 路由本身由 Module 的生产环境守卫控制。
func (s *Service) delMoneyCeiling(ctx context.Context, c *call) (any, error) {
	if err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		st.Ceiling = ceilingState{}
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// ---------------------------------------------------------------- locks

type lockKey struct {
	accountID string
	userID    int64
}

type lockEntry struct {
	mu   sync.Mutex
	refs int
}

type keyedLocks struct {
	mu      sync.Mutex
	entries map[lockKey]*lockEntry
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
