package festival

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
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

// failCode 构造指定 errcode 的业务错误。
func failCode(code int, format string, args ...any) error {
	return &businessError{code: code, message: fmt.Sprintf(format, args...)}
}

// reason 取出业务错误里的 errcode 与文案。
func reason(err error) (int, string) {
	var business *businessError
	if errors.As(err, &business) {
		return business.code, business.message
	}
	return 1, "活动数据异常"
}

// grantKind 说明一条奖励该落到哪本账。
type grantKind int

const (
	grantItem grantKind = iota
	grantCurrency
	grantAttribute
)

// grantRow 是一条待落账的奖励。
type grantRow struct {
	Kind   grantKind
	ItemID string
	Num    int64
}

// DisplayRow 是面板条目 (A1: id 是商品表键, 另给 itemId 供客户端直发路径)。
func DisplayRow(g goods, num int64) map[string]any {
	return map[string]any{
		"id": g.ID, "itemId": g.ItemID, "name": g.Name, "num": num,
		"number": num, "type": 1, "itype": g.IType, "icon": g.Icon,
	}
}

// KeyRow 是发奖条目 (A1: 只认商品表键 + num)。
func KeyRow(g goods, num int64) map[string]any {
	return map[string]any{"id": g.ID, "num": num}
}

// ItemRow 是直发条目 (A2: id 是真物品 id)。
func ItemRow(g goods, num int64) map[string]any {
	return map[string]any{
		"id": g.ItemID, "num": num, "number": num, "name": g.Name,
		"type": 1, "itype": 1, "icon": g.Icon,
	}
}

// AttributeGranter 让组合根把武门试炼的属性奖励接到拳脚模块。
// 未注入时属性条目写入角色档 _fist (固身元气/特性见解, 与 activity 模块同口径)。
type AttributeGranter func(ctx context.Context, accountID string, userID int64, id string, num int64) error

// VoucherReward 是兑换券码表的一项 (官方 tbl_voucher_list 的离线等价物)。
// 未登记券码一律按官方 errcode 9 "兑换券不存在" 拒绝, 不再允许任意新码兑元宝。
type VoucherReward struct {
	Yuanbao int64
	ItemID  string
	Day     int64
}

// cstZone 是统一的 UTC+8 活动时区 (官方服务器使用 Asia/Shanghai)。
var cstZone = time.FixedZone("CST", 8*3600)

// Service 是活动域的领域入口。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	content *Content
	counter *dataver.Counter
	now     func() time.Time

	attributeGranter AttributeGranter
	rechargeTotal    func(ctx context.Context, accountID string, userID int64) (int64, error)
	rechargeDaily    func(ctx context.Context, accountID string, userID int64) (map[string]int64, error)
	wumenProgress    func(ctx context.Context, accountID string, userID int64) wumenProgress

	locks    keyedLocks
	vouchers map[string]VoucherReward
}

// NewService 构造活动服务; roles/economy/content/counter 必须非空。
func NewService(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	content *Content,
	counter *dataver.Counter,
) (*Service, error) {
	if roles == nil || economySvc == nil || content == nil || counter == nil {
		return nil, errors.New("festival: roles, economy, content and dataver counter are required")
	}
	return &Service{
		roles:    roles,
		economy:  economySvc,
		ledger:   ledger,
		content:  content,
		counter:  counter,
		now:      func() time.Time { return time.Now().In(cstZone) },
		vouchers: map[string]VoucherReward{},
	}, nil
}

// SetAttributeGranter 注入拳脚属性落账函数 (武门试炼的 type 2/4 奖励)。
func (s *Service) SetAttributeGranter(granter AttributeGranter) { s.attributeGranter = granter }

// SetRechargeTotal 注入累计充值读取函数 (首充/叠金/聚宝盆/充值抽奖的门槛)。
// 未注入时按 0 处理: 单机没有支付渠道, 面板保持"未达成"而不是伪造可领。
func (s *Service) SetRechargeTotal(total func(ctx context.Context, accountID string, userID int64) (int64, error)) {
	s.rechargeTotal = total
}

// SetRechargeDaily 注入按自然日累计的充值额，供叠金活动计算达标天数。
func (s *Service) SetRechargeDaily(daily func(ctx context.Context, accountID string, userID int64) (map[string]int64, error)) {
	s.rechargeDaily = daily
}

// Content 暴露内嵌内容供测试断言。
func (s *Service) Content() *Content { return s.content }

// SetVoucherCatalog 注入官方券码目录 (离线没有 admin 表, 由组合根/测试提供)。
func (s *Service) SetVoucherCatalog(entries map[string]VoucherReward) {
	next := make(map[string]VoucherReward, len(entries))
	for code, reward := range entries {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		next[code] = reward
	}
	s.vouchers = next
}

// dataVer 返回下一个 dataVer。
func (s *Service) dataVer() int64 { return s.counter.Next() }

// today 返回当天日期 yyyymmdd (活动日按 05:00 分界, 与 Python 一致)。
func (s *Service) today() string {
	return s.now().Add(-5 * time.Hour).Format("20060102")
}

// lock 串行化同一角色的整段流程 (读状态 → 落账 → 写状态)。
func (s *Service) lock(accountID string, userID int64) func() {
	return s.locks.lock(lockKey{accountID: accountID, userID: userID})
}

// load 读取角色与活动状态。
func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, state{}, fmt.Errorf("festival: loading role %q/%d: %w", accountID, userID, err)
	}
	return role, loadState(role), nil
}

// mutate 在 roledata.Update 内修改活动状态。
func (s *Service) mutate(ctx context.Context, accountID string, userID int64, fn func(*state) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if err := fn(&st); err != nil {
			return err
		}
		return saveState(role, st)
	})
	if err != nil {
		return fmt.Errorf("festival: updating role %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// recharge 返回累计充值额; 没有账本时为 0。
func (s *Service) recharge(ctx context.Context, accountID string, userID int64) int64 {
	if s.rechargeTotal == nil {
		return 0
	}
	total, err := s.rechargeTotal(ctx, accountID, userID)
	if err != nil || total < 0 {
		return 0
	}
	return total
}

// balance 读取币种余额 (元宝读钱包, 其它读角色档)。
func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	view, err := s.economy.CurrencyView(ctx, accountID, userID, currency)
	if err != nil {
		return 0, fmt.Errorf("festival: reading %q balance: %w", currency, err)
	}
	return view.Number, nil
}

// spendCurrency 扣款; 余额不足时返回 errcode 1。
func (s *Service) spendCurrency(ctx context.Context, accountID string, userID int64, currency string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	current, err := s.balance(ctx, accountID, userID, currency)
	if err != nil {
		return err
	}
	if current < amount {
		return fail("%s不足，需要%d。", currency, amount)
	}
	if _, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: currency, Amount: amount}}, ""); err != nil {
		return fail("%s扣除失败。", currency)
	}
	return nil
}

// addCurrency 增加币种。
func (s *Service) addCurrency(ctx context.Context, accountID string, userID int64, currency string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if _, err := s.economy.GrantCurrencies(ctx, accountID, userID,
		[]economy.CurrencyDelta{{Currency: currency, Amount: amount}}); err != nil {
		return fmt.Errorf("festival: granting %s: %w", currency, err)
	}
	return nil
}

// grant 落账一批已验证的奖励; 中途失败时尽量回滚已落账条目。
func (s *Service) grant(ctx context.Context, accountID string, userID int64, rows []grantRow) error {
	applied := make([]grantRow, 0, len(rows))
	for _, row := range rows {
		var err error
		switch row.Kind {
		case grantCurrency:
			err = s.addCurrency(ctx, accountID, userID, row.ItemID, row.Num)
		case grantAttribute:
			err = s.grantAttribute(ctx, accountID, userID, row.ItemID, row.Num)
		default:
			if _, err = s.economy.AddItem(ctx, accountID, userID, row.ItemID, row.Num); err != nil {
				err = fmt.Errorf("festival: granting item %q: %w", row.ItemID, err)
			}
		}
		if err != nil {
			s.rollbackGrant(ctx, accountID, userID, applied)
			return err
		}
		applied = append(applied, row)
	}
	return nil
}

// grantAttribute 落账属性类奖励 (固身元气/特性见解): 必须由组合根注入拳脚
// 所属域接口 (SetAttributeGranter); 未注入时不直接写 _fist (避免越域改状态),
// 由 doc/修复记录列为待接入差异。
func (s *Service) grantAttribute(ctx context.Context, accountID string, userID int64, id string, num int64) error {
	if s.attributeGranter == nil {
		return nil
	}
	if err := s.attributeGranter(ctx, accountID, userID, strings.TrimSpace(id), num); err != nil {
		return fmt.Errorf("festival: granting attribute %q: %w", id, err)
	}
	return nil
}

// rollbackGrant 逆序撤销已落账条目 (后件失败时不留下半套奖励)。
func (s *Service) rollbackGrant(ctx context.Context, accountID string, userID int64, rows []grantRow) {
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Num <= 0 {
			continue
		}
		var err error
		switch row.Kind {
		case grantCurrency:
			_, err = s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
				[]economy.CurrencyDelta{{Currency: row.ItemID, Amount: row.Num}}, "")
		case grantAttribute:
			err = s.grantAttribute(ctx, accountID, userID, row.ItemID, -row.Num)
		default:
			_, err = s.economy.SpendItem(ctx, accountID, userID, row.ItemID, row.Num)
		}
		_ = err // 回滚失败时不覆盖原始发奖错误; 账本/角色档真实余额仍可对账
	}
}

// resolveKeys 把官方奖励对 (商品键) 解析成落账行; 未知商品直接报错。
//
// 特殊映射与 activity/rewards.go 同口径: 400017/江湖令入 jianghuling 货币账,
// 400003/固身元气、400008/特性见解写拳脚账; 其余货币/物品按 store 表解析。
func (s *Service) resolveKeys(pairs []itemPair) ([]grantRow, error) {
	rows := make([]grantRow, 0, len(pairs))
	for _, pair := range pairs {
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		id := strings.TrimSpace(pair.ID)
		switch id {
		case "400017", "yxjianghuling1":
			rows = append(rows, grantRow{Kind: grantCurrency, ItemID: "jianghuling", Num: num})
			continue
		case "400003", "accpoint":
			rows = append(rows, grantRow{Kind: grantAttribute, ItemID: "accpoint", Num: num})
			continue
		case "400008", "characterPoint":
			rows = append(rows, grantRow{Kind: grantAttribute, ItemID: "characterPoint", Num: num})
			continue
		}
		entry, ok := s.content.storeGoods(id)
		if !ok || entry.ItemID == "" {
			// 兼容直接传真 itemId 的配置。
			if byItem, found := s.content.catalogByItemID(id); found {
				entry, ok = byItem, true
			} else {
				return nil, fail("奖励商品不存在（%s）", pair.ID)
			}
		}
		kind := grantItem
		if isCurrency(entry.ItemID) {
			kind = grantCurrency
		}
		rows = append(rows, grantRow{Kind: kind, ItemID: entry.ItemID, Num: num})
	}
	if len(rows) == 0 {
		return nil, fail("奖励数据缺失")
	}
	return rows, nil
}

// keyRows 把官方奖励对渲染成 A1 面板条目。
func (s *Service) keyRows(pairs []itemPair) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(pairs))
	for _, pair := range pairs {
		entry, ok := s.content.storeGoods(pair.ID)
		if !ok || entry.ItemID == "" {
			return nil, fail("奖励商品不存在（%s）", pair.ID)
		}
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		out = append(out, DisplayRow(entry, num))
	}
	return out, nil
}

// yuanbaoSpent 返回元宝累计消耗: 钱包流水是本机唯一真账, 状态里的高水位只做缓存。
func (s *Service) yuanbaoSpent(ctx context.Context, accountID string, userID int64, st *state) (int64, error) {
	cached := st.YBConsume.Spent
	live := cached
	if s.ledger != nil {
		// 元宝是账号级币种, 钱包把 role_id 存成空串 (见 wallet.bucketFor)。
		history, err := s.ledger.History(ctx, accountID, "", 500)
		if err != nil {
			return 0, fmt.Errorf("festival: reading yuanbao history: %w", err)
		}
		var spent int64
		for _, tx := range history {
			if tx.Currency == wallet.AccountCurrency && tx.Delta < 0 {
				spent -= tx.Delta
			}
		}
		if spent > live {
			live = spent
		}
	}
	if live > cached {
		st.YBConsume.Spent = live
	}
	return live, nil
}

func roleBucket(userID int64) string { return fmt.Sprintf("%d", userID) }

// keyedLocks 按角色串行化, 与 roledata 的锁互不嵌套 (先本锁, 再 roledata 的 Update 锁)。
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
