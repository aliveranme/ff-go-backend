package activity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// Service 是活动域的领域入口。
//
// 账务边界:
//   - 物品/活动代币/活动状态都在角色档, 由同一次 roledata.Update 原子落盘;
//   - 元宝(账号级)的真源是 wallet.Ledger, 扣款成功后再镜像到角色档;
//   - 元宝扣款后若角色档写入失败, 由调用方按幂等键退款（见各购买端点）。
type Service struct {
	roles         *roledata.Service
	ledger        *wallet.Ledger
	mail          *mailbox.Service
	content       *Content
	log           *slog.Logger
	now           func() time.Time
	rechargeTotal func(ctx context.Context, accountID string, userID int64) (int64, error)
}

// NewService 构造活动领域服务。
func NewService(roles *roledata.Service, ledger *wallet.Ledger, mail *mailbox.Service, content *Content, log *slog.Logger) (*Service, error) {
	switch {
	case roles == nil:
		return nil, errors.New("activity: roledata service is required")
	case ledger == nil:
		return nil, errors.New("activity: wallet ledger is required")
	case content == nil:
		return nil, errors.New("activity: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		ledger:  ledger,
		mail:    mail,
		content: content,
		log:     log,
		now:     func() time.Time { return time.Now().In(cstZone) },
	}, nil
}

// SetRechargeTotal 注入累计充值读取函数（每日充值/累计充值档位）。
// 未注入时按 0 处理，面板保持未达成而不是伪造可领。
// cstZone 是统一的活动时区 (官方服务器 Asia/Shanghai), 与 05:00 游戏日配合。
var cstZone = time.FixedZone("CST", 8*3600)

func (s *Service) SetRechargeTotal(total func(ctx context.Context, accountID string, userID int64) (int64, error)) {
	s.rechargeTotal = total
}

func (s *Service) rechargeTotalOf(ctx context.Context, accountID string, userID int64) int64 {
	if s.rechargeTotal == nil {
		return 0
	}
	total, err := s.rechargeTotal(ctx, accountID, userID)
	if err != nil {
		s.log.WarnContext(ctx, "activity: reading recharge total", "err", err)
		return 0
	}
	return max(0, total)
}

// Content 返回内嵌内容快照（只读），供测试与后续模块查询。
func (s *Service) Content() *Content { return s.content }

// update 在一个角色档写入里完成校验、结算与状态落盘。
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
		return nil, fmt.Errorf("activity: updating role %q/%d: %w", accountID, userID, err)
	}
	return out, nil
}

// inspect 只读地加载角色与状态（面板幂等, 不写盘时用）。
func (s *Service) inspect(ctx context.Context, accountID string, userID int64) (*roledata.Role, *state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, nil, err
	}
	return role, st, nil
}

// refundYuanbao 在角色档写入失败后把已扣元宝退回（幂等键 = 原键 + :refund）。
func (s *Service) refundYuanbao(ctx context.Context, accountID string, userID int64, amount int64, key, reference string) {
	if amount <= 0 {
		return
	}
	if _, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: key + ":refund",
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      reference,
	}); err != nil {
		s.log.Error("activity: refunding yuanbao", "account", accountID, "user", userID, "amount", amount, "err", err)
	}
}

// rng 是确定性加权抽样器（货架/任务池按种子稳定，测试可复现）。
type rng struct{ state uint64 }

func newRNG(seed string) *rng {
	hash := uint64(1469598103934665603)
	for i := 0; i < len(seed); i++ {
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

// intN 返回 [0,n) 的确定性整数。
func (r *rng) intN(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.next() % uint64(n))
}

// pickWeighted 按权重数组取一个下标（权重 <=0 时按顺序兜底）。
func (r *rng) pickWeighted(weights []int64) int {
	var total int64
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return r.intN(len(weights))
	}
	draw := int64(r.next() % uint64(total))
	var acc int64
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		acc += w
		if draw < acc {
			return i
		}
	}
	return len(weights) - 1
}

// pickN 无放回加权抽取 n 项下标。
func (r *rng) pickN(weights []int64, n int) []int {
	indices := make([]int, 0, n)
	used := make([]bool, len(weights))
	for len(indices) < n {
		remaining := make([]int64, 0, len(weights))
		left := make([]int, 0, len(weights))
		for i, w := range weights {
			if used[i] {
				continue
			}
			remaining = append(remaining, w)
			left = append(left, i)
		}
		if len(left) == 0 {
			break
		}
		chosen := left[r.pickWeighted(remaining)]
		indices = append(indices, chosen)
		used[chosen] = true
	}
	return indices
}

// randInt 返回 [lo,hi] 的随机整数（非确定性路径: 抽奖/骰子）。
func randInt(lo, hi int64) int64 {
	if hi <= lo {
		return lo
	}
	return lo + rand.Int64N(hi-lo+1)
}

// pickWeightedRandom 按权重随机取一个下标（抽奖用, 不要求可复现）。
func pickWeightedRandom(weights []int64) int {
	var total int64
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return rand.IntN(len(weights))
	}
	draw := rand.Int64N(total)
	var acc int64
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		acc += w
		if draw < acc {
			return i
		}
	}
	return len(weights) - 1
}
