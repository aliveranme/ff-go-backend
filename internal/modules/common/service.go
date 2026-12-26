package common

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Service 是 CommonController 这批接口的领域入口。
type Service struct {
	roles    *roledata.Service
	versions *dataver.Counter
	ledger   *wallet.Ledger
	content  *Content
	log      *slog.Logger
	now      func() time.Time

	// rechargeTotal 由组合根注入 miscextra 的累计充值账本（totalPay1 面板）。
	rechargeTotal func(ctx context.Context, accountID string, userID int64) (int64, error)
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, versions *dataver.Counter, ledger *wallet.Ledger, content *Content, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("common: roledata service is required")
	}
	if versions == nil {
		return nil, errors.New("common: dataver counter is required")
	}
	if ledger == nil {
		return nil, errors.New("common: wallet ledger is required")
	}
	if content == nil {
		return nil, errors.New("common: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:    roles,
		versions: versions,
		ledger:   ledger,
		content:  content,
		log:      log,
		now:      func() time.Time { return time.Now().In(cstZone) },
	}, nil
}

// Content 暴露只读配表。
func (s *Service) Content() *Content { return s.content }

// SetRechargeTotal 注入累计充值读取函数 (get_spend_info totalPay1)。
func (s *Service) SetRechargeTotal(total func(ctx context.Context, accountID string, userID int64) (int64, error)) {
	s.rechargeTotal = total
}

// mutate 在 roledata.Update 内读写 _common。
func (s *Service) mutate(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if err := fn(role, st); err != nil {
			return err
		}
		return saveState(role, st)
	})
	if err != nil {
		return fmt.Errorf("common: updating %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// update 与 mutate 相同, 但把应答一起带出。
func (s *Service) update(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) (map[string]any, error)) (map[string]any, error) {
	var out map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		result, err := fn(role, st)
		if err != nil {
			return err
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = result
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("common: updating %q/%d: %w", accountID, userID, err)
	}
	return out, nil
}

// roleBucket 是钱包角色分桶 (与 social/economy 一致)。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// ledgerNonce 给每次真正落账的尝试一个唯一后缀。逻辑幂等由 _common 的
// 购买/领奖回执保证; 账本键不能复用, 否则"落账后存档失败→退款→重试"
// 会命中旧的幂等记录而不真正扣款。
var ledgerNonce atomic.Uint64

func uniqueLedgerSuffix() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10) + ":" +
		strconv.FormatUint(ledgerNonce.Add(1), 10)
}

// walletKey 限制幂等键长度并带上账号/角色, 避免跨角色串账。
func (s *Service) walletKey(key, accountID string, userID int64, currency, direction string) string {
	key = strings.TrimSpace(key)
	if len(key) > 96 {
		key = key[:96]
	}
	return fmt.Sprintf("common:%s:%d:%s:%s:%s", accountID, userID, currency, direction, key)
}

// balance 读某币种余额。元宝的真源是钱包, 其它币种在角色档。
func (s *Service) balance(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string) (int64, error) {
	if currency == wallet.AccountCurrency {
		return s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
	}
	return role.Currency(currency), nil
}

// addCurrency 入账某币种 (元宝走钱包并同步角色档镜像, 其它走角色档)。
func (s *Service) addCurrency(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string, amount int64, key, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, role, accountID, userID, currency)
	}
	if currency == wallet.AccountCurrency {
		result, err := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: s.walletKey(key, accountID, userID, currency, "credit"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      reference,
		})
		if err != nil {
			return 0, fmt.Errorf("common: crediting %d %s: %w", amount, currency, err)
		}
		role.SetInt(currency, result.Balance)
		return result.Balance, nil
	}
	return role.AddCurrency(currency, amount, 0)
}

// spendCurrency 扣某币种; 余额不足回官方文案。
func (s *Service) spendCurrency(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string, amount int64, key, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, role, accountID, userID, currency)
	}
	if currency == wallet.AccountCurrency {
		have, err := s.balance(ctx, role, accountID, userID, currency)
		if err != nil {
			return 0, err
		}
		if have < amount {
			return 0, fail(codeBusiness, "元宝不足，无法购买")
		}
		result, err := s.ledger.Debit(ctx, wallet.Entry{
			IdempotencyKey: s.walletKey(key, accountID, userID, currency, "debit"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      reference,
		})
		if err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) {
				return 0, fail(codeBusiness, "元宝不足，无法购买")
			}
			return 0, fmt.Errorf("common: spending %d %s: %w", amount, currency, err)
		}
		role.SetInt(currency, result.Balance)
		return result.Balance, nil
	}
	if role == nil {
		return 0, fail(codeBusiness, "扣款失败，无法购买")
	}
	left, err := role.SpendCurrency(currency, amount)
	if err != nil {
		return 0, fail(codeBusiness, "银票不足，无法购买")
	}
	return left, nil
}

// refund 在角色存档失败后回滚一次钱包扣款; 失败只记有界日志。
func (s *Service) refund(ctx context.Context, role *roledata.Role, accountID string, userID int64, currency string, amount int64, key, reference string) {
	if amount <= 0 {
		return
	}
	if role == nil && currency != wallet.AccountCurrency {
		s.log.Error("common: cannot refund wallet-less currency", "currency", currency)
		return
	}
	if currency == wallet.AccountCurrency {
		if _, err := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: s.walletKey(key+":refund", accountID, userID, currency, "credit"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      reference,
		}); err != nil {
			s.log.Error("common: refunding wallet debit", "currency", currency, "err", boundedMessage(err))
		}
		return
	}
	if _, err := role.AddCurrency(currency, amount, 0); err != nil {
		s.log.Error("common: refunding role currency", "currency", currency, "err", boundedMessage(err))
	}
}

// grantRoleItem 往角色背包发货, 并确认数量真的增加 (roledata 对不支持的
// 容器形状会静默忽略, 不能把状态改成功而物品没发出去)。
func grantRoleItem(role *roledata.Role, itemID string, amount int64) bool {
	if role == nil || itemID == "" || amount <= 0 {
		return false
	}
	before := role.ItemCount(itemID)
	role.AddItem(itemID, amount)
	return role.ItemCount(itemID) > before
}

// currencyLabel 是官方不足提示里的中文币种名。
func currencyLabel(currency string) string {
	switch currency {
	case "yuanbao":
		return "元宝"
	case "yinpiao":
		return "银票"
	case "meiyu":
		return "美誉"
	case "money":
		return "银两"
	}
	return currency
}

// gameDay 返回 05:00 切日的活动日键 (与 activity/miscextra 一致)。
func gameDay(now time.Time) string {
	return now.Add(-5 * time.Hour).Format("20060102")
}

// rng 是确定性抽样器, 让货架在测试与重试时保持稳定。
type rng struct{ state uint64 }

func newRNG(seed string) *rng {
	hash := uint64(1469598103934665603)
	for i := range len(seed) {
		hash ^= uint64(seed[i])
		hash *= 1099511628211
	}
	if hash == 0 {
		hash = 1
	}
	return &rng{state: hash}
}

func (r *rng) next() uint64 {
	r.state ^= r.state << 13
	r.state ^= r.state >> 7
	r.state ^= r.state << 17
	return r.state
}

// intn 返回 [0,n) 的确定值。
func (r *rng) intn(n int) int {
	if n <= 1 {
		return 0
	}
	return int(r.next() % uint64(n))
}

// shuffle 用确定性 rng 打乱切片。
func (r *rng) shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		j := r.intn(i + 1)
		swap(i, j)
	}
}

// cstZone 统一使用官方 UTC+8 时区做日切（G7-512）。
var cstZone = time.FixedZone("CST", 8*3600)
