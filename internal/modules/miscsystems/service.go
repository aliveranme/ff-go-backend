package miscsystems

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Mailer 是 mailbox.Service 的最小接口：背包满/指定邮箱发放时投递系统邮件。
type Mailer interface {
	Deliver(ctx context.Context, accountID string, userID int64, title, contents string, items []mailbox.SystemItem) (int64, error)
}

// Service 是 miscsystems 的领域入口。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	counter *dataver.Counter
	mailer  Mailer
	store   *Store
	content *Content
	now     func() time.Time
	log     *slog.Logger
}

// NewService 构造服务；依赖不完整的服务不会注册路由。
func NewService(roles *roledata.Service, economySvc *economy.Service, ledger *wallet.Ledger,
	counter *dataver.Counter, mailer Mailer, store *Store, content *Content, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		counter: counter,
		mailer:  mailer,
		store:   store,
		content: content,
		now:     time.Now,
		log:     log,
	}
}

// ready 报告服务是否具备挂路由的最低依赖。
func (s *Service) ready() bool {
	return s != nil && s.roles != nil && s.economy != nil && s.store != nil && s.content != nil
}

// apiError 是带官方 errcode 的业务拒绝。
type apiError struct {
	code int
	msg  string
}

func (e *apiError) Error() string { return e.msg }

func fail(code int, format string, args ...any) error {
	return &apiError{code: code, msg: fmt.Sprintf(format, args...)}
}

// failCodeMessage 是官方固定文案的快捷方式。
func failMessage(code int, msg string) error { return &apiError{code: code, msg: msg} }

// roleBucket 与 economy/wallet 的角色分桶一致。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// addCurrencies 入账一组货币：已登记币种走 economy（元宝进钱包），
// 尚未登记的官方币种（如 guanyingquan / paymaskmake）直接写角色档。
//
// wallet/economy 的币种登记表在别的包，本包不能扩展；未登记时 economy 在
// 写入前就返回 ErrUnknownCurrency，因此回退是安全的。
func (s *Service) addCurrencies(ctx context.Context, accountID string, userID int64, deltas []economy.CurrencyDelta) (map[string]int64, error) {
	if len(deltas) == 0 {
		return map[string]int64{}, nil
	}
	result, err := s.economy.GrantCurrencyNumbers(ctx, accountID, userID, deltas)
	if err == nil {
		balances := make(map[string]int64, len(result.Entries))
		for currency, entry := range result.Entries {
			balances[currency] = entry.Count
		}
		return balances, nil
	}
	if !errors.Is(err, wallet.ErrUnknownCurrency) {
		return nil, err
	}
	return s.mutateRoleCurrencies(ctx, accountID, userID, deltas, 1)
}

// spendCurrencies 扣除一组货币，语义与官方 remove：不足时整体失败。
func (s *Service) spendCurrencies(ctx context.Context, accountID string, userID int64, deltas []economy.CurrencyDelta) (map[string]int64, error) {
	if len(deltas) == 0 {
		return map[string]int64{}, nil
	}
	update, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove", deltas, "")
	if err == nil {
		return update.Balances, nil
	}
	if !errors.Is(err, wallet.ErrUnknownCurrency) {
		return nil, err
	}
	return s.mutateRoleCurrencies(ctx, accountID, userID, deltas, -1)
}

// mutateRoleCurrencies 是 economy 未登记币种的回退实现。
// sign=1 入账，sign=-1 扣除；不递增 currencyVersion（这些都是官方老币种）。
func (s *Service) mutateRoleCurrencies(ctx context.Context, accountID string, userID int64, deltas []economy.CurrencyDelta, sign int64) (map[string]int64, error) {
	merged := make(map[string]int64, len(deltas))
	order := make([]string, 0, len(deltas))
	for _, delta := range deltas {
		name := strings.TrimSpace(delta.Currency)
		if name == "" {
			return nil, fmt.Errorf("miscsystems: empty currency")
		}
		if name == wallet.AccountCurrency {
			return nil, fmt.Errorf("miscsystems: account currency %q needs the wallet path", name)
		}
		if _, ok := merged[name]; !ok {
			order = append(order, name)
		}
		merged[name] += delta.Amount
	}
	balances := make(map[string]int64, len(merged))
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		for _, name := range order {
			amount := merged[name]
			if amount < 0 {
				amount = -amount
			}
			if sign < 0 {
				next, err := role.SpendCurrency(name, amount)
				if err != nil {
					return err
				}
				balances[name] = next
				continue
			}
			next, err := role.AddCurrency(name, amount, 0)
			if err != nil {
				return err
			}
			balances[name] = next
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return balances, nil
}

// currency 读取单个币种余额（元宝读钱包，其它读角色档，未登记币种读角色档）。
func (s *Service) currency(ctx context.Context, accountID string, userID int64, name string) (int64, error) {
	view, err := s.economy.CurrencyView(ctx, accountID, userID, name)
	if err == nil {
		return view.Number, nil
	}
	if !errors.Is(err, wallet.ErrUnknownCurrency) {
		return 0, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return 0, err
	}
	return role.Currency(name), nil
}

// walletBalance 读取账号级钱包余额（声望/元宝等官方账号币种）。
func (s *Service) walletBalance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	if s.ledger == nil {
		return 0, nil
	}
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
}

// updateState 读取 _misc、执行 fn、写回角色档；fn 返回错误时整次更新不落盘。
func (s *Service) updateState(ctx context.Context, accountID string, userID int64, fn func(st *state, role *roledata.Role) error) error {
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.ensure()
		if s.now != nil {
			st.rollDay(s.now())
		}
		if err := fn(&st, role); err != nil {
			return err
		}
		role.Doc[miscKey] = st
		return nil
	})
}

// loadRoleState 读角色档与 _misc（不取写锁）。
func (s *Service) loadRoleState(ctx context.Context, accountID string, userID int64) (*roledata.Role, state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, state{}, err
	}
	st := loadState(role)
	st.ensure()
	if s.now != nil {
		st.rollDay(s.now())
	}
	return role, st, nil
}

// nowTime 返回可注入的当前时间。
func (s *Service) nowTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// broadcastDataVer 返回递增后的 dataVer（官方 __saveAction 的等价物）。
func (s *Service) broadcastDataVer() int64 {
	if s.counter == nil {
		return 0
	}
	return s.counter.Next()
}

// deliverMail 投递一封带物品的系统邮件。
func (s *Service) deliverMail(ctx context.Context, accountID string, userID int64, title, contents string, items []mailbox.SystemItem) error {
	if s.mailer == nil {
		return fmt.Errorf("miscsystems: mailbox service not configured")
	}
	if _, err := s.mailer.Deliver(ctx, accountID, userID, title, contents, items); err != nil {
		return fmt.Errorf("miscsystems: delivering mail: %w", err)
	}
	return nil
}

// grantByGoodsID 把 shoplist 商品键换成 itemId 后入账（官方 NewGoods::GoodsProcess）。
func (s *Service) grantByGoodsID(ctx context.Context, accountID string, userID int64, goodsID string, num int64) error {
	good, ok := s.content.Good(goodsID)
	if !ok {
		return fmt.Errorf("miscsystems: unknown goods %q", goodsID)
	}
	if good.ItemID == "" || num <= 0 {
		return nil
	}
	_, err := s.economy.AddItem(ctx, accountID, userID, good.ItemID, num)
	return err
}

// businessMessage 提取业务错误。
func businessMessage(err error) (int, string, bool) {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.code, apiErr.msg, true
	}
	return 0, "", false
}
