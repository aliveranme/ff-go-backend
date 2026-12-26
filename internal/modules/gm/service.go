package gm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

const (
	// 角色档键。GM 没有独立账本: 所有动作都落到对应模块的真实账本
	// (角色子档 JSON/对象, 或 wallet.Ledger), 不再新造调试键。
	selfSkillKey    = "_selfskill"
	teacherBuildKey = "_teacherBuild"
	meridianKey     = "_meridian"
	fistKey         = "_fist"
	shopKey         = "_shop"
	socialKey       = "_social"
	festivalKey     = "_festivalState"
	hangupKey       = "_hangup"
	tasksystemKey   = "_tasksystem"
	dailyMiscKey    = "_dailyMiscState"
	dreamWorldKey   = "_dreamworld"
	mapshopKey      = "_mapshop"
	contentFillKey  = "_contentFill"
	miscKey         = "_misc"
	anecdoteKey     = "_anecdote"

	// 历史版本 GM 写过的影子键。只允许在清理端删除它们, 不再写入。
	legacyGMExamKey     = "_gmExam"
	legacyGMOfficialKey = "_gmOfficial"
	legacyGMDailyKey    = "_gmDaily"
)

// Service 是 GM 调试动作的领域入口。所有角色档写入都走 roledata.Update,
// 钱包写入走规范化后的 wallet.Ledger。
type Service struct {
	roles      *roledata.Service
	economy    *economy.Service
	ledger     *wallet.Ledger
	counter    *dataver.Counter
	log        *slog.Logger
	now        func() int64
	seq        atomic.Uint64
	themeReset func(context.Context, string) error
}

func newService(roles *roledata.Service, economySvc *economy.Service, ledger *wallet.Ledger, counter *dataver.Counter, log *slog.Logger) *Service {
	return &Service{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		counter: counter,
		log:     log,
		now:     func() int64 { return time.Now().Unix() },
	}
}

func defaultNow() int64 { return time.Now().Unix() }

func (s *Service) ready() bool { return s != nil && s.roles != nil && s.ledger != nil }

// nextDataVer 返回本次动作的 dataVer; 计数器缺失时退回秒级时间戳。
func (s *Service) nextDataVer() int64 {
	if s.counter != nil {
		return s.counter.Next()
	}
	return s.now()
}

func (s *Service) update(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role) error) error {
	return s.roles.Update(ctx, accountID, userID, fn)
}

func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, error) {
	return s.roles.Load(ctx, accountID, userID)
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

func (s *Service) idempotencyKey(accountID string, userID int64, ref string) string {
	return fmt.Sprintf("gm:%s:%d:%s:%d:%d", accountID, userID, ref, s.now(), s.seq.Add(1))
}

// credit 增加钱包余额并返回新余额。GM 加币是累加语义 (官方 testCurrency
// action=add 同样不幂等), 每次点击生成新的幂等键。
func (s *Service) credit(ctx context.Context, accountID string, userID int64, currency string, amount int64, ref string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	result, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: s.idempotencyKey(accountID, userID, ref),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      ref,
	})
	if err != nil {
		return 0, err
	}
	return result.Balance, nil
}

func (s *Service) debit(ctx context.Context, accountID string, userID int64, currency string, amount int64, ref string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	result, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: s.idempotencyKey(accountID, userID, ref),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      ref,
	})
	if err != nil {
		return 0, err
	}
	return result.Balance, nil
}

func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
}

// changeCurrency 执行 add/remove/set 三种官方语义 (钱包直写, 供师门属性等
// 由 wallet 账本承载的币种使用)。
func (s *Service) changeCurrency(ctx context.Context, accountID string, userID int64, currency string, action string, num int64) (int64, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "add":
		// Official Currency::test calls add(abs(num)); a negative add is still an addition.
		return s.credit(ctx, accountID, userID, currency, abs(num), "gm")
	case "remove", "sub", "debit":
		return s.debit(ctx, accountID, userID, currency, abs(num), "gm")
	case "set":
		if num < 0 {
			num = 0
		}
		current, err := s.balance(ctx, accountID, userID, currency)
		if err != nil {
			return 0, err
		}
		switch {
		case num > current:
			return s.credit(ctx, accountID, userID, currency, num-current, "gm-set")
		case num < current:
			return s.debit(ctx, accountID, userID, currency, current-num, "gm-set")
		default:
			return current, nil
		}
	default:
		return 0, fmt.Errorf("%w: unknown action %q", errBadRequest, action)
	}
}

// economyCurrencyChange 通过 economy 的货币账本执行 add/remove/set。
//
// test_currency / test_add_martial_currency 改的是 shop、economy、homeland、
// dailymisc 读取的货币；这些模块共用 economy 的货币口径 (元宝在 wallet 且
// 投影角色档, 其它币种在角色档)，不再由 GM 另写一份 wallet 角色桶。
func (s *Service) economyCurrencyChange(ctx context.Context, accountID string, userID int64, currency string, action string, num int64) (int64, int64, error) {
	if s.economy == nil {
		balance, err := s.changeCurrency(ctx, accountID, userID, currency, action, num)
		return balance, 0, err
	}
	action = strings.ToLower(strings.TrimSpace(action))
	mode := "add"
	delta := int64(0)
	switch action {
	case "", "add":
		delta = abs(num)
	case "remove", "sub", "debit":
		mode = "remove"
		delta = abs(num)
	case "set":
		balance, err := s.setEconomyCurrencyAtomic(ctx, accountID, userID, currency, num)
		if err != nil {
			return 0, 0, err
		}
		return balance, 0, nil
	default:
		return 0, 0, fmt.Errorf("%w: unknown action %q", errBadRequest, action)
	}
	if delta == 0 {
		view, err := s.economy.CurrencyView(ctx, accountID, userID, currency)
		if err != nil {
			if errors.Is(err, roledata.ErrNotFound) {
				balance, fallbackErr := s.changeCurrency(ctx, accountID, userID, currency, action, num)
				return balance, 0, fallbackErr
			}
			return 0, 0, err
		}
		return view.Number, view.CurrencyVersion, nil
	}
	update, err := s.economy.UpdateCurrencies(ctx, accountID, userID, mode,
		[]economy.CurrencyDelta{{Currency: currency, Amount: delta}}, "")
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			balance, fallbackErr := s.changeCurrency(ctx, accountID, userID, currency, action, num)
			return balance, 0, fallbackErr
		}
		return 0, 0, err
	}
	return update.Balances[currency], update.CurrencyVersion, nil
}

// setEconomyCurrencyAtomic 在一个 SQLite 事务内读取并设置目标余额，避免
// 先读后写并发时把两次 set 叠加成错误值：元宝在 wallet 事务内调整并投影
// 角色档，其余币种写角色档货币字段。角色档不存在时退回旧钱包行为。
func (s *Service) setEconomyCurrencyAtomic(ctx context.Context, accountID string, userID int64, currency string, num int64) (int64, error) {
	if num < 0 {
		num = 0
	}
	currency = strings.TrimSpace(currency)
	if !wallet.IsKnownCurrency(currency) {
		return 0, fmt.Errorf("%w: unknown currency %q", errBadRequest, currency)
	}
	if s.roles == nil || s.ledger == nil {
		return 0, fmt.Errorf("%w: gm service is not ready", errBadRequest)
	}
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var balance int64
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return err
		}
		if currency == wallet.AccountCurrency {
			current, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), currency)
			if err != nil {
				return err
			}
			switch {
			case num > current:
				if _, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
					IdempotencyKey: s.idempotencyKey(accountID, userID, "gm-set"),
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       currency,
					Amount:         num - current,
					Reference:      "gm-set",
				}); err != nil {
					return err
				}
			case num < current:
				if _, err := s.ledger.DebitInTx(ctx, tx.SQL, wallet.Entry{
					IdempotencyKey: s.idempotencyKey(accountID, userID, "gm-set"),
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       currency,
					Amount:         current - num,
					Reference:      "gm-set",
				}); err != nil {
					return err
				}
			}
			role.SetInt(currency, num)
		} else {
			role.SetInt(currency, num)
		}
		balance = num
		return tx.Save(ctx, role)
	})
	if errors.Is(err, roledata.ErrNotFound) {
		return s.changeCurrency(ctx, accountID, userID, currency, "set", num)
	}
	if err != nil {
		return 0, err
	}
	return balance, nil
}

// economyCurrencyBalance 读取 economy 口径的余额与货币版本。
func (s *Service) economyCurrencyBalance(ctx context.Context, accountID string, userID int64, currency string) (int64, int64, error) {
	if s.economy == nil {
		balance, err := s.balance(ctx, accountID, userID, currency)
		return balance, 0, err
	}
	view, err := s.economy.CurrencyView(ctx, accountID, userID, currency)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			balance, fallbackErr := s.balance(ctx, accountID, userID, currency)
			return balance, 0, fallbackErr
		}
		return 0, 0, err
	}
	return view.Number, view.CurrencyVersion, nil
}

func isInsufficientCurrency(err error) bool {
	return errors.Is(err, wallet.ErrInsufficientFunds) ||
		errors.Is(err, roledata.ErrInsufficientCurrency)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---- 角色档 JSON 容器辅助 ----

// documentMap 读取 role.Doc[key] 的对象; 不存在或形状不符时返回空对象。
func documentMap(role *roledata.Role, key string) map[string]any {
	if role == nil {
		return map[string]any{}
	}
	out, ok := role.Doc[key].(map[string]any)
	if !ok || out == nil {
		out = map[string]any{}
		role.Doc[key] = out
	}
	return out
}

// stateDocument 读取以 JSON 字符串保存的角色档子档 (如 _fist/_meridian)。
func stateDocument(role *roledata.Role, key string) (map[string]any, error) {
	raw := role.String(key)
	if raw == "" {
		return map[string]any{}, nil
	}
	out, err := decodeObject([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("gm: decoding role field %s: %w", key, err)
	}
	return out, nil
}

func storeStateDocument(role *roledata.Role, key string, value map[string]any) error {
	encoded, err := encodeObject(value)
	if err != nil {
		return fmt.Errorf("gm: encoding role field %s: %w", key, err)
	}
	role.SetString(key, string(encoded))
	return nil
}

func failCode(err error) int {
	switch {
	case errors.Is(err, errBadRequest):
		return 1
	case errors.Is(err, roledata.ErrNotFound):
		return 1
	case errors.Is(err, roledata.ErrInsufficientCurrency), errors.Is(err, roledata.ErrInsufficientItem):
		return 1
	case errors.Is(err, wallet.ErrInsufficientFunds), errors.Is(err, wallet.ErrUnknownCurrency):
		return 1
	default:
		return 3
	}
}
