package meridian

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// PracticeLedger 是拳脚模块提供的练功资源账（心神/笃志）最小接口。
// 状态仍由 fist 模块独占读写，经脉域只做调用，不直接改 _fist。
type PracticeLedger interface {
	UsePracticeXinShen(ctx context.Context, accountID string, userID, amount int64) error
	AddPracticeXinShen(ctx context.Context, accountID string, userID, amount int64) (int64, int64, error)
	UsePracticeTili(ctx context.Context, accountID string, userID, amount int64) error
	AddPracticeTili(ctx context.Context, accountID string, userID, amount int64) (int64, int64, error)
}

// Service is the hidden-meridian / practice / insight domain service.
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	content  *Content
	counter  *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
	practice PracticeLedger
}

// NewService wires the domain. content and roles are required; counter may be
// nil (responses then fall back to a wall-clock dataVer), log may be nil.
func NewService(roles *roledata.Service, economySvc *economy.Service, content *Content, counter *dataver.Counter, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("meridian: roledata service is required")
	}
	if economySvc == nil {
		return nil, errors.New("meridian: economy service is required")
	}
	if content == nil {
		return nil, errors.New("meridian: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		economy: economySvc,
		content: content,
		counter: counter,
		log:     log,
		now:     time.Now,
	}, nil
}

func (s *Service) nowUnix() int64 { return s.now().Unix() }

// updateHidden runs fn inside one role update and persists the state.
func (s *Service) updateHidden(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *hiddenState) error) error {
	return s.updateHiddenWith(ctx, accountID, userID, true, fn)
}

// updateHiddenWith 是 updateHidden 的内部实现；autoImprint 为 true 时先按镜像
// 修复被客户端上传抹掉的 m_meridianImprintings（SyncImprintings 需要单独控制）。
func (s *Service) updateHiddenWith(ctx context.Context, accountID string, userID int64, autoImprint bool, fn func(*roledata.Role, *hiddenState) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		state := loadHidden(s.content, role, s.now())
		if autoImprint {
			reconcileImprintings(role, state, false)
		}
		if err := fn(role, state); err != nil {
			return err
		}
		return saveHidden(role, state)
	})
	if err != nil {
		return s.wrapRoleError("hidden meridian update", err)
	}
	return nil
}

// readHidden loads a role and its hidden-meridian state. If the client upload
// erased/rolled back m_meridianImprintings, it is repaired from the server-side
// mirror (stored inside _meridian) and persisted before returning.
func (s *Service) readHidden(ctx context.Context, accountID string, userID int64) (*roledata.Role, *hiddenState, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, s.wrapRoleError("loading role", err)
	}
	state := loadHidden(s.content, role, s.now())
	result := reconcileImprintings(role, state, false)
	if result.Status == "restored" || result.Status == "updated" {
		var repaired *roledata.Role
		err := s.roles.Update(ctx, accountID, userID, func(current *roledata.Role) error {
			repairedState := loadHidden(s.content, current, s.now())
			reconcileImprintings(current, repairedState, false)
			if err := saveHidden(current, repairedState); err != nil {
				return err
			}
			repaired = current
			return nil
		})
		if err != nil {
			return nil, nil, s.wrapRoleError("repairing imprintings", err)
		}
		role = repaired
		state = loadHidden(s.content, role, s.now())
	}
	return role, state, nil
}

func (s *Service) wrapRoleError(action string, err error) error {
	if _, ok := businessMessage(err); ok {
		return err
	}
	if errors.Is(err, roledata.ErrNotFound) {
		return fail("获取存档失败")
	}
	return fmt.Errorf("meridian: %s: %w", action, err)
}

// balance returns the 养真丹 count from the economy item ledger.
func (s *Service) balance(ctx context.Context, accountID string, userID int64) (int64, error) {
	item, err := s.economy.Item(ctx, accountID, userID, residualItemID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return 0, fail("获取存档失败")
		}
		return 0, fmt.Errorf("meridian: reading %s balance: %w", residualItemID, err)
	}
	return item.Count, nil
}

// spendPills deducts n 养真丹, refusing when the balance is short.
func (s *Service) spendPills(ctx context.Context, accountID string, userID int64, n int64) error {
	if n <= 0 {
		return nil
	}
	if _, err := s.economy.SpendItem(ctx, accountID, userID, residualItemID, n); err != nil {
		if errors.Is(err, roledata.ErrInsufficientItem) {
			return fail("养真丹不足，无法加速")
		}
		return fmt.Errorf("meridian: spending %d %s: %w", n, residualItemID, err)
	}
	return nil
}

func (s *Service) refundPills(ctx context.Context, accountID string, userID int64, n int64) {
	if n <= 0 {
		return
	}
	if _, err := s.economy.AddItem(ctx, accountID, userID, residualItemID, n); err != nil {
		s.log.Error("refunding ygpill", "account", accountID, "user", userID, "count", n, "err", err)
	}
}

// spendResources charges a table resource list as role currencies.
func (s *Service) spendResources(ctx context.Context, accountID string, userID int64, costs []Cost, label string) error {
	deltas := make([]economy.CurrencyDelta, 0, len(costs))
	for _, cost := range costs {
		if cost.ID == "" || cost.Amount <= 0 {
			continue
		}
		// UpdateCurrencies applies the sign of the action, so a removal takes a
		// positive amount.
		deltas = append(deltas, economy.CurrencyDelta{Currency: cost.ID, Amount: cost.Amount})
	}
	if len(deltas) == 0 {
		return nil
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove", deltas, ""); err != nil {
		if errors.Is(err, roledata.ErrInsufficientCurrency) || errors.Is(err, wallet.ErrInsufficientFunds) {
			return fail("当前" + label + "所需资源不足")
		}
		return fmt.Errorf("meridian: charging %s resources: %w", label, err)
	}
	return nil
}

func (s *Service) refundResources(ctx context.Context, accountID string, userID int64, costs []Cost) {
	deltas := make([]economy.CurrencyDelta, 0, len(costs))
	for _, cost := range costs {
		if cost.ID == "" || cost.Amount <= 0 {
			continue
		}
		deltas = append(deltas, economy.CurrencyDelta{Currency: cost.ID, Amount: cost.Amount})
	}
	if len(deltas) == 0 {
		return
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "add", deltas, ""); err != nil {
		s.log.Error("refunding meridian resources", "account", accountID, "user", userID, "err", err)
	}
}

// addEnergy credits meditateenergy to the role wallet.
func (s *Service) addEnergy(ctx context.Context, accountID string, userID int64, n int64) error {
	if n == 0 {
		return nil
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "add",
		[]economy.CurrencyDelta{{Currency: "meditateenergy", Amount: n}}, ""); err != nil {
		return fmt.Errorf("meridian: crediting meditateenergy: %w", err)
	}
	return nil
}

// spendEnergy deducts meditateenergy, refusing when the balance is short.
func (s *Service) spendEnergy(ctx context.Context, accountID string, userID int64, n int64) error {
	if n <= 0 {
		return nil
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: "meditateenergy", Amount: n}}, ""); err != nil {
		if errors.Is(err, roledata.ErrInsufficientCurrency) || errors.Is(err, wallet.ErrInsufficientFunds) {
			return fail("尘世感悟不足")
		}
		return fmt.Errorf("meridian: spending meditateenergy: %w", err)
	}
	return nil
}

func currencyVersion(role *roledata.Role) int64 {
	if version := role.Int("currencyVersion"); version > 0 {
		return version
	}
	return economy.DefaultCurrencyVersion
}

func (s *Service) nextDataVer() int64 {
	if s.counter != nil {
		return s.counter.Next()
	}
	return s.nowUnix()
}

// HiddenInfo implements GET get_hidden_meridian_info: the client reads
// data.ygpill as a number.
func (s *Service) HiddenInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	// 读一次隐藏脉状态：若客户端上传冲掉了天赋印记，这里会从 _meridian 镜像修复。
	if _, _, err := s.readHidden(ctx, accountID, userID); err != nil {
		return nil, err
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ygpill": count}, nil
}

// UnlockGems implements unlock_hidden_meridian_gems. Unlocking an already
// unlocked link is idempotent and never charges twice.
func (s *Service) UnlockGems(ctx context.Context, accountID string, userID int64, linkID string) (map[string]any, error) {
	link, ok := s.content.Link(linkID)
	if !ok {
		return nil, fail("玄络不存在")
	}
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	already := containsString(state.Buffs, linkID)
	if !already {
		if err := s.spendResources(ctx, accountID, userID, link.Resource, "解锁玄络"); err != nil {
			return nil, err
		}
	}

	var response map[string]any
	added := false
	err = s.updateHidden(ctx, accountID, userID, func(role *roledata.Role, current *hiddenState) error {
		if !containsString(current.Buffs, linkID) {
			current.Buffs = append(current.Buffs, linkID)
			current.mark(s.now(), "unlock_hidden_meridian_gems", "unlocked "+linkID+" ("+link.Name+")")
			bumpVersion(current)
			added = true
		}
		response = map[string]any{
			"version":         current.Version,
			"currencyVersion": currencyVersion(role),
		}
		return nil
	})
	charged := !already
	if err != nil {
		if charged {
			s.refundResources(ctx, accountID, userID, link.Resource)
		}
		return nil, err
	}
	if charged && !added {
		// Another request unlocked it between our read and update; refund the
		// duplicate charge outside the role lock.
		s.refundResources(ctx, accountID, userID, link.Resource)
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// StartVessel implements start_thoroughfare_vessel.
func (s *Service) StartVessel(ctx context.Context, accountID string, userID int64, acupointID string) (map[string]any, error) {
	acupoint, ok := s.content.Acupoint(acupointID)
	if !ok {
		return nil, fail("窍关不存在")
	}
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	chartID, ok := s.content.ChartOf(acupointID)
	if !ok {
		return nil, fail("该窍关不属于任何玄脉图")
	}
	if chartID != state.ChartID {
		return nil, fail("该窍关不属于当前玄脉图")
	}
	if state.Acupoint.Active && state.Acupoint.ID == acupointID {
		// Retry of a request whose response was lost: nothing to charge.
		count, err := s.balance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"count": count, "version": state.Version}, nil
	}
	groove, ok := s.content.GrooveOf(chartID, acupointID)
	if !ok {
		return nil, fail("该窍关不属于当前玄脉图")
	}
	activated := state.Activated[chartID]
	for _, group := range groove.Pre {
		for _, required := range group {
			if !containsString(activated, required) {
				return nil, fail("前置窍关尚未激活")
			}
		}
	}
	seconds := acupoint.Time
	if seconds <= 0 {
		return nil, fail("窍关配置缺少冲穴时长")
	}
	if err := s.spendResources(ctx, accountID, userID, acupoint.Resource, "冲穴"); err != nil {
		return nil, err
	}

	var response map[string]any
	err = s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		now := s.nowUnix()
		current.Acupoint = slot{Active: true, ID: acupointID, StartTime: now, FinishTime: now + seconds, Time: seconds}
		current.mark(s.now(), "start_thoroughfare_vessel",
			fmt.Sprintf("started %s (%s) for %ds", acupointID, acupoint.Name, seconds))
		response = map[string]any{"version": bumpVersion(current)}
		return nil
	})
	if err != nil {
		s.refundResources(ctx, accountID, userID, acupoint.Resource)
		return nil, err
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// FinishVessel implements finish_thoroughfare_vessel.
func (s *Service) FinishVessel(ctx context.Context, accountID string, userID int64, acupointID string) (map[string]any, error) {
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		target := acupointID
		if target == "" {
			target = current.Acupoint.ID
		}
		if !current.Acupoint.Active {
			// A retry of a finish whose response was lost: the acupoint is
			// already activated, so report the current version honestly.
			if chartID, ok := s.content.ChartOf(target); ok && chartID == current.ChartID &&
				containsString(current.Activated[chartID], target) {
				response = map[string]any{"version": current.Version}
				return nil
			}
			return fail("当前没有进行中的冲穴")
		}
		if target == "" || target != current.Acupoint.ID {
			return fail("冲穴目标不匹配")
		}
		if s.nowUnix()+2 < current.Acupoint.FinishTime {
			return fail("冲穴尚未完成")
		}
		chartID, ok := s.content.ChartOf(target)
		if !ok {
			chartID = current.ChartID
		}
		current.Activated[chartID] = appendUnique(current.Activated[chartID], target)
		current.Acupoint = newSlot()
		if s.allActivated(current, chartID) {
			current.YuQi = false
		}
		current.mark(s.now(), "finish_thoroughfare_vessel",
			fmt.Sprintf("finished %s (%s, %d activated)", target, chartID, len(current.Activated[chartID])))
		response = map[string]any{"version": bumpVersion(current)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// CancelVessel implements cancel_thoroughfare_vessel. The resources already
// paid are not refunded (official behaviour: the event is rolled back, the
// consumption stays spent).
func (s *Service) CancelVessel(ctx context.Context, accountID string, userID int64, acupointID string) (map[string]any, error) {
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		if !current.Acupoint.Active {
			return fail("当前没有进行中的冲穴")
		}
		if acupointID != "" && acupointID != current.Acupoint.ID {
			return fail("冲穴目标不匹配")
		}
		cancelled := current.Acupoint.ID
		current.Acupoint = newSlot()
		current.mark(s.now(), "cancel_thoroughfare_vessel", "cancelled "+cancelled)
		response = map[string]any{"version": bumpVersion(current), "cost": int64(0)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// AccelerateVessel implements accelerate_thoroughfare_vessel.
func (s *Service) AccelerateVessel(ctx context.Context, accountID string, userID int64, acupointID string, cost int64) (map[string]any, error) {
	return s.accelerate(ctx, accountID, userID, acupointID, cost, false)
}

// AccelerateBreakThrough implements accelerate_break_through_realm.
func (s *Service) AccelerateBreakThrough(ctx context.Context, accountID string, userID int64, chartID string, cost int64) (map[string]any, error) {
	return s.accelerate(ctx, accountID, userID, chartID, cost, true)
}

// accelerate shortens the running event. The charged pill count is
// min(requested, pills still needed, pills owned); nothing is charged when the
// remaining time already fits or the balance is empty.
func (s *Service) accelerate(ctx context.Context, accountID string, userID int64, id string, cost int64, breakthrough bool) (map[string]any, error) {
	if cost < 0 {
		cost = 0
	}
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	target := &state.Acupoint
	label := "冲脉"
	if breakthrough {
		target = &state.BreakThrough
		label = "破境"
	}
	if !target.Active {
		return nil, fail("当前没有进行中的" + label)
	}
	if id != "" && id != target.ID {
		return nil, fail(label + "目标不匹配")
	}
	remain := target.FinishTime - s.nowUnix()
	have, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if remain <= 0 {
		return map[string]any{
			"cost":        int64(0),
			"count":       have,
			"version":     state.Version,
			"speedUpTime": int64(0),
			"finishTime":  target.FinishTime,
		}, nil
	}
	maxCost := int64(math.Ceil(float64(remain) / float64(speedUpSeconds)))
	real := minInt64(cost, minInt64(maxCost, have))
	if real <= 0 {
		return map[string]any{
			"cost":        int64(0),
			"count":       have,
			"version":     state.Version,
			"speedUpTime": int64(0),
			"finishTime":  target.FinishTime,
		}, nil
	}
	if err := s.spendPills(ctx, accountID, userID, real); err != nil {
		return nil, err
	}

	var response map[string]any
	used := int64(0)
	err = s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		slot := &current.Acupoint
		if breakthrough {
			slot = &current.BreakThrough
		}
		if !slot.Active || (id != "" && id != slot.ID) {
			return fail(label + "目标不匹配")
		}
		remainNow := slot.FinishTime - s.nowUnix()
		if remainNow < 0 {
			remainNow = 0
		}
		allowed := int64(math.Ceil(float64(remainNow) / float64(speedUpSeconds)))
		used = minInt64(real, allowed)
		if used > 0 {
			slot.FinishTime -= used * speedUpSeconds
		}
		current.mark(s.now(), "accelerate_"+label,
			fmt.Sprintf("used %d %s (%ds remain)", used, residualItemID, maxInt64(slot.FinishTime-s.nowUnix(), 0)))
		bumpVersion(current)
		response = map[string]any{
			"cost":        used,
			"speedUpTime": used * speedUpSeconds,
			"finishTime":  slot.FinishTime,
			"version":     current.Version,
		}
		return nil
	})
	if err != nil {
		s.refundPills(ctx, accountID, userID, real)
		return nil, err
	}
	if used < real {
		s.refundPills(ctx, accountID, userID, real-used)
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// StartBreakThrough implements start_break_through_realm.
func (s *Service) StartBreakThrough(ctx context.Context, accountID string, userID int64, chartID string) (map[string]any, error) {
	role, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if chartID == "" {
		chartID = state.ChartID
	}
	chart, ok := s.content.Chart(chartID)
	if !ok {
		return nil, fail("玄脉图不存在")
	}
	if chartID != state.ChartID {
		return nil, fail("只能对当前玄脉图破境")
	}
	if state.BreakThrough.Active && state.BreakThrough.ID == chartID {
		// Retry of a request whose response was lost: nothing to charge.
		count, err := s.balance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"count":           count,
			"version":         state.Version,
			"currencyVersion": currencyVersion(role),
		}, nil
	}
	// 破境前置：当前玄脉图所有窍关必须已激活，且不能是最高层玄脉图。
	if !s.allActivated(state, state.ChartID) {
		return nil, fail("当前玄脉图窍关尚未全部激活，无法破境")
	}
	if _, hasNext := s.content.ChartByClass(chart.Class + 1); !hasNext {
		return nil, fail("当前玄脉图已是最高境界，无法继续破境")
	}
	seconds := chart.Time
	if seconds <= 0 {
		return nil, fail("玄脉图配置缺少破境时长")
	}
	if err := s.spendResources(ctx, accountID, userID, chart.Resource, "破境"); err != nil {
		return nil, err
	}

	var response map[string]any
	err = s.updateHidden(ctx, accountID, userID, func(role *roledata.Role, current *hiddenState) error {
		now := s.nowUnix()
		current.ChartID = chartID
		current.BreakThrough = slot{Active: true, ID: chartID, StartTime: now, FinishTime: now + seconds, Time: seconds}
		current.mark(s.now(), "start_break_through_realm",
			fmt.Sprintf("started %s (%s) for %ds", chartID, chart.Name, seconds))
		response = map[string]any{
			"version":         bumpVersion(current),
			"currencyVersion": currencyVersion(role),
		}
		return nil
	})
	if err != nil {
		s.refundResources(ctx, accountID, userID, chart.Resource)
		return nil, err
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// FinishBreakThrough implements finish_break_through_realm: the next chart by
// class becomes current and 余炁 is enabled.
func (s *Service) FinishBreakThrough(ctx context.Context, accountID string, userID int64, chartID string) (map[string]any, error) {
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		target := chartID
		if target == "" {
			target = current.BreakThrough.ID
		}
		if target == "" {
			target = current.ChartID
		}
		if !current.BreakThrough.Active {
			// A retry of a finish whose response was lost: the chart already
			// advanced and 余炁 points at it.
			if current.YuQiChart != "" && target == current.YuQiChart {
				response = map[string]any{"version": current.Version}
				return nil
			}
			return fail("当前没有进行中的破境")
		}
		if target != current.BreakThrough.ID {
			return fail("破境目标不匹配")
		}
		if s.nowUnix()+2 < current.BreakThrough.FinishTime {
			return fail("破境尚未完成")
		}
		chart, ok := s.content.Chart(target)
		if !ok {
			return fail("玄脉图不存在")
		}
		if !s.allActivated(current, target) {
			return fail("当前玄脉图窍关尚未全部激活，无法破境")
		}
		current.BreakThrough = newSlot()
		current.YuQi = true
		current.YuQiChart = target
		if next, ok := s.content.ChartByClass(chart.Class + 1); ok {
			current.ChartID = next.ID
			current.Activated[current.ChartID] = []string{}
			current.Attached = map[string]string{}
		}
		current.mark(s.now(), "finish_break_through_realm",
			fmt.Sprintf("finished %s -> %s", target, current.ChartID))
		response = map[string]any{"version": bumpVersion(current)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// CancelBreakThrough implements cancel_break_through_realm.
func (s *Service) CancelBreakThrough(ctx context.Context, accountID string, userID int64, chartID string) (map[string]any, error) {
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		if !current.BreakThrough.Active {
			return fail("当前没有进行中的破境")
		}
		if chartID != "" && chartID != current.BreakThrough.ID {
			return fail("破境目标不匹配")
		}
		cancelled := current.BreakThrough.ID
		current.BreakThrough = newSlot()
		current.mark(s.now(), "cancel_break_through_realm", "cancelled "+cancelled)
		response = map[string]any{"version": bumpVersion(current), "cost": int64(0)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	count, err := s.balance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	response["count"] = count
	return response, nil
}

// ExecuteGuidance implements execute_sectGuidance: one weekly guidance
// shortens the running event by guidanceSpeedUp seconds.
func (s *Service) ExecuteGuidance(ctx context.Context, accountID string, userID int64, id string) (map[string]any, error) {
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, current *hiddenState) error {
		target := &current.Acupoint
		if _, isChart := s.content.Chart(id); isChart || id == current.ChartID {
			target = &current.BreakThrough
		}
		if !target.Active {
			target = &current.BreakThrough
			if !target.Active {
				target = &current.Acupoint
			}
		}
		if !target.Active {
			return fail("当前不在修炼状态，无法进行指点")
		}
		if current.GuidanceCount <= 0 {
			return fail("本周师门指点次数已用尽")
		}
		target.FinishTime -= guidanceSpeedUp
		current.GuidanceCount--
		current.mark(s.now(), "execute_sectGuidance",
			fmt.Sprintf("shortened %s by %ds, %d left", target.ID, guidanceSpeedUp, current.GuidanceCount))
		response = map[string]any{
			"speedUpTime":   int64(guidanceSpeedUp),
			"version":       bumpVersion(current),
			"guidanceCount": current.GuidanceCount,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// GuidanceInfo implements get_sectGuidance_info.
func (s *Service) GuidanceInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"guidanceCount": state.GuidanceCount,
		"speedUpTime":   int64(guidanceSpeedUp),
		"list":          []any{},
	}, nil
}

func (s *Service) allActivated(state *hiddenState, chartID string) bool {
	chart, ok := s.content.Chart(chartID)
	if !ok || len(chart.Grooves) == 0 {
		return false
	}
	activated := state.Activated[chartID]
	for _, groove := range chart.Grooves {
		if !containsString(activated, groove.ID) {
			return false
		}
	}
	return true
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
