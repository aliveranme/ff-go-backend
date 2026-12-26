package shop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// Service 是商店域的领域入口。
//
// 账务边界:
//   - 货币/物品的真源是角色档 (roledata) 与钱包账本 (wallet.Ledger);
//     economy.Service 提供它们的只读视图与单币种入账。
//   - 一次购买必须"校验限购/库存 → 扣货币 → 发货 → 记收据"一起生效,
//     因此购买走 roledata.InTransaction 的**单次 SQLite 事务**: 角色档状态、
//     收据与元宝钱包流水 (wallet.*InTx) 一起提交或一起回滚。
//   - 幂等键由请求键派生, 客户端重发命中角色档收据直接回放; 元宝扣款回滚后
//     重试也不会留下影子扣款。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	content *Content
	store   *Store
	log     *slog.Logger
	now     func() time.Time
}

// NewService 构造领域服务; roles/economy/ledger/content 必须非空。
func NewService(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	store *Store,
	content *Content,
	log *slog.Logger,
) (*Service, error) {
	switch {
	case roles == nil:
		return nil, errors.New("shop: roledata service is required")
	case economySvc == nil:
		return nil, errors.New("shop: economy service is required")
	case ledger == nil:
		return nil, errors.New("shop: wallet ledger is required")
	case content == nil:
		return nil, errors.New("shop: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		content: content,
		store:   store,
		log:     log,
		now:     time.Now,
	}, nil
}

// Content 返回只读内容层 (供测试与组合根检查)。
func (s *Service) Content() *Content { return s.content }

// charge 是一次扣款请求; Amount 为正。
type charge struct {
	Currency string
	Amount   int64
}

// grant 是一次发货请求。
type grant struct {
	ItemID string
	Count  int64
}

// purchaseRequest 描述一次原子购买。
type purchaseRequest struct {
	Endpoint   string
	RequestKey string
	ItemID     string
	Charges    []charge
	Grants     []grant
	Gains      []charge
	// Consumes 是本次必须从背包扣除的物品（卖出/赎回），与加币同事务。
	Consumes []grant
	// CreditYuanbao 是本次要入账的元宝 (名士福利这类纯发放).
	CreditYuanbao int64
	// DynamicGains 在 Prepare 之后计算实际入账 (按每日额度截断时用)。
	DynamicGains func(st *roleState) []charge
	// Prepare 在扣款前校验并改写服务端账 (库存/限购/货架); 返回错误即整单作废。
	Prepare func(st *roleState) error
	// Response 在扣款/发货之后生成应答, 同时作为幂等回执内容。
	Response func(role *roledata.Role, st *roleState) map[string]any
}

// purchaseResult 是购买结果; Replayed 表示命中收据回放。
type purchaseResult struct {
	Payload  map[string]any
	Replayed bool
}

// purchase 在同一 SQLite 事务里完成角色档校验/扣款/发货/收据与钱包流水:
// roledata.InTransaction + wallet.*InTx 保证元宝扣/加与角色档状态要么一起
// 提交、要么一起回滚 (不会出现扣了元宝但权益/发货没落盘)。
func (s *Service) purchase(
	ctx context.Context,
	accountID string,
	userID int64,
	req purchaseRequest,
) (purchaseResult, error) {
	if req.Response == nil {
		return purchaseResult{}, fmt.Errorf("shop: purchase without response builder: %w", ErrInvalidRequest)
	}
	var (
		result  purchaseResult
		charged int64
	)
	walletKey := s.walletKey(req.RequestKey)
	if walletKey == "" {
		generated, err := newRequestKey()
		if err != nil {
			return purchaseResult{}, err
		}
		walletKey = generated
	}
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return err
		}
		st := stateOf(role)
		if payload, ok := st.receipt(req.RequestKey); ok {
			result.Payload = payload
			result.Replayed = true
			return errReplay
		}
		if req.Prepare != nil {
			if err := req.Prepare(st); err != nil {
				return err
			}
		}
		if req.DynamicGains != nil {
			req.Gains = req.DynamicGains(st)
		}
		for _, c := range req.Consumes {
			if c.Count <= 0 || c.ItemID == "" {
				continue
			}
			if role.ItemCount(c.ItemID) < c.Count {
				return fmt.Errorf("shop: consuming %d %s: %w", c.Count, c.ItemID, roledata.ErrInsufficientItem)
			}
			if _, err := role.SpendItem(c.ItemID, c.Count); err != nil {
				return fmt.Errorf("shop: consuming %d %s: %w", c.Count, c.ItemID, err)
			}
		}
		for _, c := range req.Charges {
			if c.Amount <= 0 || c.Currency == "" || c.Currency == wallet.AccountCurrency {
				continue
			}
			if have := role.Currency(c.Currency); have < c.Amount {
				return insufficient(c.Currency, c.Amount, have)
			}
		}
		var yuanbao int64
		for _, c := range req.Charges {
			if c.Currency == wallet.AccountCurrency && c.Amount > 0 {
				yuanbao += c.Amount
			}
		}
		var balance int64
		if yuanbao > 0 {
			applied, err := s.ledger.DebitInTx(ctx, tx.SQL, wallet.Entry{
				IdempotencyKey: walletKey,
				AccountID:      accountID,
				RoleID:         roleBucket(userID),
				Currency:       wallet.AccountCurrency,
				Amount:         yuanbao,
				Reference:      "shop:" + req.Endpoint,
			})
			if err != nil {
				return fmt.Errorf("shop: charging %d yuanbao for %s: %w", yuanbao, req.Endpoint, err)
			}
			charged = yuanbao
			balance = applied.Balance
		}
		for _, c := range req.Charges {
			if c.Amount <= 0 || c.Currency == "" || c.Currency == wallet.AccountCurrency {
				continue
			}
			if _, err := role.AddCurrency(c.Currency, -c.Amount, 0); err != nil {
				return fmt.Errorf("shop: spending %d %s: %w", c.Amount, c.Currency, err)
			}
		}
		if req.CreditYuanbao > 0 {
			applied, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
				IdempotencyKey: walletKey + ":credit",
				AccountID:      accountID,
				RoleID:         roleBucket(userID),
				Currency:       wallet.AccountCurrency,
				Amount:         req.CreditYuanbao,
				Reference:      "shop:" + req.Endpoint,
			})
			if err != nil {
				return fmt.Errorf("shop: crediting %d yuanbao for %s: %w", req.CreditYuanbao, req.Endpoint, err)
			}
			balance = applied.Balance
		}
		for _, g := range req.Gains {
			if g.Amount <= 0 || g.Currency == "" {
				continue
			}
			if g.Currency == wallet.AccountCurrency {
				return fmt.Errorf("shop: yuanbao gains need the wallet: %w", ErrInvalidRequest)
			}
			if _, err := role.AddCurrency(g.Currency, g.Amount, 0); err != nil {
				return fmt.Errorf("shop: granting %d %s: %w", g.Amount, g.Currency, err)
			}
		}
		if yuanbao > 0 || req.CreditYuanbao > 0 {
			role.SetInt(wallet.AccountCurrency, balance)
		}
		for _, g := range req.Grants {
			if g.Count <= 0 || g.ItemID == "" {
				continue
			}
			if err := s.grantGood(role, g.ItemID, g.Count); err != nil {
				return err
			}
		}
		payload := req.Response(role, st)
		st.putReceipt(req.RequestKey, req.Endpoint, payload, s.now().Unix())
		result.Payload = payload
		return tx.Save(ctx, role)
	})
	switch {
	case errors.Is(err, errReplay):
		return result, nil
	case err != nil:
		return purchaseResult{}, err
	}
	s.audit(ctx, accountID, userID, req, charged)
	return result, nil
}

// grantGood 按商品类型发货:
//   - 钱包注册表里的货币键 (money/amartial/skillUpItemNN 等) 写角色档货币,
//     不能塞进背包堆叠 (否则武学/续卷系统扣不到);
//   - 自创/改良道具 (catalog itype=12, 如神思卷轴) 写 `_misc.prop`, 与
//     add_prop / inheritskin 共用同一本道具账;
//   - 其余物品照常进背包。
func (s *Service) grantGood(role *roledata.Role, itemID string, count int64) error {
	if count <= 0 || itemID == "" {
		return nil
	}
	if itemID == wallet.AccountCurrency {
		return fmt.Errorf("shop: yuanbao grants need the wallet: %w", ErrInvalidRequest)
	}
	// 江湖令商品键 (400017 / yxjianghuling1) 的唯一账本是钱包/角色档币种
	// jianghuling；不能塞进物品账，否则名武录抽奖扣钱包时余额永远为 0（G7-401）。
	switch itemID {
	case "400017", "yxjianghuling1":
		itemID = "jianghuling"
	}
	if economy.IsKnownCurrency(itemID) {
		if _, err := role.AddCurrency(itemID, count, 0); err != nil {
			return fmt.Errorf("shop: granting %d %s: %w", count, itemID, err)
		}
		return nil
	}
	if item, ok := s.content.Item(itemID); ok && item.IType == 12 && itemID != "canghuangling" {
		return addMiscProp(role, itemID, count)
	}
	role.AddItem(itemID, count)
	return nil
}

// addMiscProp 把创作/改良道具数量累加到 `_misc.prop` (官方 add_prop 账)。
func addMiscProp(role *roledata.Role, propID string, count int64) error {
	misc, ok := role.Doc["_misc"].(map[string]any)
	if !ok || misc == nil {
		misc = map[string]any{}
		role.Doc["_misc"] = misc
	}
	props, ok := misc["prop"].(map[string]any)
	if !ok || props == nil {
		props = map[string]any{}
		misc["prop"] = props
	}
	props[propID] = int64Value(props[propID]) + count
	return nil
}

// audit 记录服务端真实结算过的购买; 失败只记日志, 不影响业务结果。
func (s *Service) audit(ctx context.Context, accountID string, userID int64, req purchaseRequest, charged int64) {
	if s.store == nil {
		return
	}
	currency := ""
	amount := charged
	itemID := req.ItemID
	if amount == 0 {
		for _, c := range req.Charges {
			if c.Amount > 0 {
				currency, amount = c.Currency, c.Amount
				break
			}
		}
	}
	if currency == "" && charged > 0 {
		currency = wallet.AccountCurrency
	}
	quantity := int64(0)
	if len(req.Grants) == 1 {
		quantity = req.Grants[0].Count
		if itemID == "" {
			itemID = req.Grants[0].ItemID
		}
	}
	record := PurchaseRecord{
		AccountID:  accountID,
		UserID:     userID,
		RequestKey: req.RequestKey,
		Endpoint:   req.Endpoint,
		ItemID:     itemID,
		Currency:   currency,
		Amount:     amount,
		Quantity:   quantity,
		CreatedAt:  s.now(),
	}
	if err := s.store.Record(ctx, record); err != nil {
		s.log.Warn("shop: recording purchase audit", "endpoint", req.Endpoint, "err", err)
	}
}

// walletKey 把请求键折叠成钱包幂等键: 同一请求键必然落到同一笔元宝流水。
func (s *Service) walletKey(requestKey string) string {
	if requestKey == "" {
		return ""
	}
	return "shop:" + strconv.FormatUint(hash64(requestKey), 36)
}

// spendYuanbao 单扣元宝 (刷新费这类没有发货的扣款)。
func (s *Service) spendYuanbao(ctx context.Context, accountID string, userID int64, endpoint string, amount int64, key string) (int64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("shop: non-positive yuanbao charge: %w", ErrInvalidRequest)
	}
	var balance int64
	result, err := s.purchase(ctx, accountID, userID, purchaseRequest{
		Endpoint:   endpoint,
		RequestKey: key,
		Charges:    []charge{{Currency: wallet.AccountCurrency, Amount: amount}},
		Response: func(role *roledata.Role, _ *roleState) map[string]any {
			return map[string]any{
				"total_yuanbao":  role.Currency(wallet.AccountCurrency),
				"remove_yuanbao": amount,
			}
		},
	})
	if err != nil {
		return 0, err
	}
	if value, ok := toInt64(result.Payload["total_yuanbao"]); ok {
		balance = value
	}
	return balance, nil
}

func insufficient(currency string, need, have int64) error {
	return fmt.Errorf("shop: %s needs %d, have %d: %w", currency, need, have, ErrInsufficientCurrency)
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// Balance 读取某币种余额; 元宝走钱包, 其它币种走角色档。
func (s *Service) Balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	view, err := s.economy.CurrencyView(ctx, accountID, userID, currency)
	if err != nil {
		return 0, err
	}
	return view.Number, nil
}

// GrantCurrency 给角色入账 (活动积分 / 名士福利 / 请安贡献点)。
func (s *Service) GrantCurrency(ctx context.Context, accountID string, userID int64, currency string, amount int64) (int64, error) {
	if amount <= 0 {
		return s.Balance(ctx, accountID, userID, currency)
	}
	granted, err := s.economy.GrantCurrencies(ctx, accountID, userID, []economy.CurrencyDelta{
		{Currency: currency, Amount: amount},
	})
	if err != nil {
		return 0, err
	}
	return granted.Balances[currency], nil
}

// shelfView 是货架快照 (keys + 每件剩余库存)。
type shelfView struct {
	Keys   []string
	Stocks map[string]int64
}

// ensureShelf 读取或生成 scope|period 的货架并落盘。
func (s *Service) ensureShelf(
	ctx context.Context,
	accountID string,
	userID int64,
	scope, period string,
	pool []string,
	n int,
) (shelfView, error) {
	var view shelfView
	key := scope + "|" + period
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		node := stateOf(role).shelf(key, period, pool, n, 0)
		view.Keys = append([]string(nil), node.Keys...)
		view.Stocks = make(map[string]int64, len(node.Stocks))
		for key, value := range node.Stocks {
			view.Stocks[key] = value
		}
		return nil
	})
	if err != nil {
		return shelfView{}, err
	}
	return view, nil
}

// rotateShelf 强制换一批货 (刷新): 新货架用新的 key 落盘, 旧货架库存随之作废。
func (s *Service) rotateShelf(
	ctx context.Context,
	accountID string,
	userID int64,
	scope, period string,
	pool []string,
	n int,
	rotate int,
) (shelfView, error) {
	var view shelfView
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		seq := st.nextSeq()
		key := scope + "|" + period + "#" + strconv.FormatInt(seq, 10)
		node := st.shelf(key, period, pool, n, rotate)
		view.Keys = append([]string(nil), node.Keys...)
		view.Stocks = make(map[string]int64, len(node.Stocks))
		for key, value := range node.Stocks {
			view.Stocks[key] = value
		}
		return nil
	})
	if err != nil {
		return shelfView{}, err
	}
	return view, nil
}

// gameDay / gameWeek 便捷方法, 单据周期统一走服务时钟。
func (s *Service) gameDay() string  { return gameDay(s.now()) }
func (s *Service) gameWeek() string { return gameWeek(s.now()) }
