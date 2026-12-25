package gm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

const (
	// 角色档键。GM 没有独立账本: 能落到既有角色的字段就写既有字段,
	// 其余模块尚未移植的域各用一个下划线前缀的调试字段, 详见 doc.go。
	selfSkillKey     = "_selfskill"
	teacherTaskKey   = "teacherTask"
	teacherBuildKey  = "_teacherBuild"
	meridianKey      = "_meridian"
	fistKey          = "_fist"
	shopKey          = "_shop"
	socialKey        = "_social"
	festivalKey      = "_festivalState"
	hangupKey        = "_hangup"
	tasksKey         = "tasks"
	gmExamKey        = "_gmExam"
	gmDailyKey       = "_gmDaily"
	gmAnniversaryKey = "_gmAnniversary"
	gmWishKey        = "_gmWish"
	gmOfficialKey    = "_gmOfficial"
	dreamWorldKey    = "_dreamWorld"
	anecdoteKey      = "_anecdote"
	gmPrivilegeKey   = "_gmPrivilege"
)

// Service 是 GM 调试动作的领域入口。所有角色档写入都走 roledata.Update,
// 钱包写入走规范化后的 wallet.Ledger。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	counter *dataver.Counter
	log     *slog.Logger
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

// changeCurrency 执行 add/remove/set 三种官方语义。
func (s *Service) changeCurrency(ctx context.Context, accountID string, userID int64, currency string, action string, num int64) (int64, error) {
	switch action {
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
