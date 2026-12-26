package intelligence

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// DailyView 是 get_intelligence_data 的三态应答。
// errcode 0=已买, 1=已上传待买, 2=今日未上传, 三者都带 data。
type DailyView struct {
	Code int64
	Data map[string]any
}

// Service 是江湖情报的领域入口。
//
// 官方把当日账本放在 Redis, 把已购买记录放在 tbl_new_user_intelligence;
// 本服把两者合并进角色档的 _intelligence, 与角色存档同一次落盘。
// 元宝走钱包账本 (唯一真源), 银票在角色档内随同一笔 Update 扣减;
// 碎银 (currency_type 0/1) 与官方一致不在服务端扣。
type Service struct {
	roles    *roledata.Service
	ledger   *wallet.Ledger
	versions *dataver.Counter
	now      func() time.Time
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, ledger *wallet.Ledger, versions *dataver.Counter) (*Service, error) {
	if roles == nil {
		return nil, errors.New("intelligence: roledata service is required")
	}
	if ledger == nil {
		return nil, errors.New("intelligence: wallet ledger is required")
	}
	if versions == nil {
		return nil, errors.New("intelligence: dataver counter is required")
	}
	return &Service{
		roles:    roles,
		ledger:   ledger,
		versions: versions,
		now:      time.Now,
	}, nil
}

// GetIntelligenceData 实现 GET /api/v5/get_intelligence_data。
//
// 三态与官方一致: 未上传回 errcode 2 + 已购买列表; 已上传未买回
// errcode 1 + currency_type/price; 已买回 errcode 0 + intelligence_list。
func (s *Service) GetIntelligenceData(ctx context.Context, accountID string, userID int64) (DailyView, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return DailyView{}, wrapf("intelligence: loading role", err)
	}
	st, err := loadState(role, s.now())
	if err != nil {
		return DailyView{}, err
	}
	if !st.Daily.Uploaded {
		return DailyView{Code: codeNotUploaded, Data: map[string]any{
			"bought_intelligence_list": st.purchasedIDs(rowIntelligence),
			"bought_technique_list":    st.purchasedIDs(rowTechnique),
		}}, nil
	}
	data := map[string]any{
		"currency_type": st.Daily.CurrencyType,
		"price":         st.Daily.Price,
	}
	if !st.Daily.Bought {
		return DailyView{Code: codeBusiness, Data: data}, nil
	}
	data["intelligence_list"] = itemsPayload(st.Daily.Intelligence)
	return DailyView{Code: 0, Data: data}, nil
}

// UploadIntelligenceData 实现 POST /api/v5/upload_intelligence_data。
//
// 客户端在 errcode 2 分支现场抽情报后上传, 所以一天只接受一次;
// 已购买过同一 id 的阅读状态会合并进当日列表 (官方
// getUserIntelligenceToArray 的语义)。
func (s *Service) UploadIntelligenceData(ctx context.Context, accountID string, userID int64, req uploadRequest) (map[string]any, error) {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role, s.now())
		if err != nil {
			return err
		}
		if st.Daily.Uploaded {
			return fail(codeBusiness, "今日情报已经存在，无需再次上传")
		}
		// 官方模板表校验：价格/币种不再采信上行原文，必须与官方模板四元组一致。
		tpl, ok := matchTemplate(req)
		if !ok {
			return fail(codeBusiness, "参数错误")
		}
		intelligence := itemsFromIDs(req.Intelligence)
		for at := range intelligence {
			if row := st.purchasedByType(rowIntelligence, intelligence[at].ID); row >= 0 {
				intelligence[at].Read = st.Purchased[row].Read
			}
		}
		sequence := st.Daily.Sequence + 1
		st.Daily = daily{
			Uploaded:     true,
			TemplateID:   tpl.ID,
			CurrencyType: tpl.CurrencyType,
			Price:        tpl.Price,
			Intelligence: intelligence,
			Techniques:   req.Techniques,
			Sequence:     sequence,
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf("intelligence: uploading daily bundle", err)
	}
	return map[string]any{}, nil
}

// BuyDayIntelligence 实现 GET /api/v5/buy_day_intelligence。
//
// 每日只能购买一次: 官方 Redis 的 is_buy 闸门与已购买行在同一个事务里;
// 本服把扣款与插入行放在同一笔角色 Update 内, 银票在存档里原子扣减,
// 元宝在钱包账本扣减后同步角色档镜像。重复请求不再扣款。
func (s *Service) BuyDayIntelligence(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role, s.now())
		if err != nil {
			return err
		}
		if !st.Daily.Uploaded {
			return fail(codeBusiness, "当前没有情报可以购买")
		}
		if st.Daily.Bought {
			return fail(codeBusiness, "今日已经购买情报，无需重复购买")
		}
		// 以模板表为准重算价格与币种：旧档没有 template_id 时，至少要求
		// (currency_type, price) 落在官方模板组合内，不接受 0 元/未知币种。
		if st.Daily.TemplateID > 0 {
			tpl, ok := templateByID(st.Daily.TemplateID)
			if !ok || tpl.CurrencyType != st.Daily.CurrencyType || tpl.Price != st.Daily.Price {
				return fail(codeBusiness, "参数错误")
			}
		} else if !pricingAllowed(st.Daily.CurrencyType, st.Daily.Price) {
			return fail(codeBusiness, "参数错误")
		}
		balance, err := s.charge(ctx, accountID, userID, role, st)
		if err != nil {
			return err
		}
		rows := make([]purchase, 0, len(st.Daily.Intelligence)+len(st.Daily.Techniques))
		for _, item := range st.Daily.Intelligence {
			rows = append(rows, purchase{ID: item.ID, Type: rowIntelligence, Read: item.Read})
		}
		for _, id := range st.Daily.Techniques {
			rows = append(rows, purchase{ID: id, Type: rowTechnique})
		}
		st.insertPurchases(rows)
		st.Daily.Bought = true
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"currency_type":     st.Daily.CurrencyType,
			"remove_price":      st.Daily.Price,
			"intelligence_list": itemsPayload(st.Daily.Intelligence),
			"balance":           balance,
		}
		return nil
	})
	if err != nil {
		return nil, wrapf("intelligence: buying daily bundle", err)
	}
	return data, nil
}

// charge 按官方模板推导出的币种/价格扣款：1 碎银（角色 money）、
// 2 银票（角色 yinpiao）、3 元宝（wallet 账本）；价格 <=0 或未知币种拒绝。
// 返回扣款后的该币种余额。
func (s *Service) charge(ctx context.Context, accountID string, userID int64, role *roledata.Role, st *state) (int64, error) {
	price := st.Daily.Price
	if price <= 0 {
		return 0, fail(codeBusiness, "参数错误")
	}
	switch st.Daily.CurrencyType {
	case 1:
		balance, err := role.SpendCurrency("money", price)
		if err != nil {
			if errors.Is(err, roledata.ErrInsufficientCurrency) {
				return 0, fail(codeBusiness, "购买失败，你的碎银不足")
			}
			return 0, err
		}
		return balance, nil
	case 2:
		balance, err := role.SpendCurrency("yinpiao", price)
		if err != nil {
			if errors.Is(err, roledata.ErrInsufficientCurrency) {
				return 0, fail(codeBusiness, "购买失败，你的银票不足")
			}
			return 0, err
		}
		return balance, nil
	case 3:
		bucket := roleBucket(userID)
		balance, err := s.ledger.Balance(ctx, accountID, bucket, wallet.AccountCurrency)
		if err != nil {
			return 0, err
		}
		if balance < price {
			return 0, fail(codeBusiness, "购买失败，你的元宝不足")
		}
		result, err := s.ledger.Debit(ctx, wallet.Entry{
			IdempotencyKey: s.buyKey(accountID, userID, st),
			AccountID:      accountID,
			RoleID:         bucket,
			Currency:       wallet.AccountCurrency,
			Amount:         price,
			Reference:      "buy_day_intelligence",
		})
		if err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) {
				return 0, fail(codeBusiness, "购买失败，你的元宝不足")
			}
			return 0, err
		}
		role.SetInt(wallet.AccountCurrency, result.Balance)
		return result.Balance, nil
	default:
		return 0, fail(codeBusiness, "参数错误")
	}
}

// buyKey 是元宝扣款的幂等键: 同一天同一批上传只扣一次, 响应丢失后的
// 重试回放同一笔账; 删除当日缓存并重新上传后 Sequence 变化, 会重新扣款。
func (s *Service) buyKey(accountID string, userID int64, st *state) string {
	return fmt.Sprintf("intelligence:buy:%s:%d:%s:%d:%d",
		accountID, userID, st.Day, st.Daily.Sequence, st.Daily.Price)
}

// TechniqueList 实现 GET /api/v5/get_technique_list。
//
// 官方回所有 intelligence_type=1 的已购买行 ({id, is_read}),
// 购买时 technique_list 为空则列表也为空 (不伪造秘辛)。
func (s *Service) TechniqueList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf("intelligence: loading role", err)
	}
	st, err := loadState(role, s.now())
	if err != nil {
		return nil, err
	}
	list := make([]any, 0, len(st.Purchased))
	for _, row := range st.Purchased {
		if row.Type == rowTechnique {
			list = append(list, map[string]any{"id": row.ID, "is_read": readFlag(row.Read)})
		}
	}
	return map[string]any{"technique_list": list}, nil
}

// ReadIntelligence 实现 POST /api/v5/read_intelligence。
//
// type 1/2 是普通情报 (必须当天已购买), type 3 是技巧类 (必须已购买该行);
// 已读再读直接成功, 不重复写档 (官方同样幂等)。
func (s *Service) ReadIntelligence(ctx context.Context, accountID string, userID int64, req readRequest) (map[string]any, error) {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role, s.now())
		if err != nil {
			return err
		}
		switch req.Type {
		case 1, 2:
			if !st.Daily.Uploaded {
				return fail(codeBusiness, "当前没有情报可阅读")
			}
			if !st.Daily.Bought {
				return fail(codeBusiness, "今天还没有购买情报，无法阅读")
			}
			at := dailyIndex(st.Daily.Intelligence, req.ID)
			if at < 0 {
				return fail(codeBusiness, "参数错误")
			}
			if st.Daily.Intelligence[at].Read {
				return nil
			}
			st.Daily.Intelligence[at].Read = true
			st.markPurchasedRead(req.ID)
			return saveState(role, st)
		case 3:
			at := st.purchasedIndex(req.ID)
			if at < 0 {
				return fail(codeBusiness, "没有秘辛可以阅读")
			}
			if st.Purchased[at].Read {
				return nil
			}
			st.markPurchasedRead(req.ID)
			return saveState(role, st)
		default:
			return fail(codeBusiness, "参数错误")
		}
	})
	if err != nil {
		return nil, wrapf("intelligence: reading intelligence", err)
	}
	return map[string]any{}, nil
}

// DeleteDayIntelligence 实现测试路由 GET /api/v5/delete_day_intelligence。
// 只删当日账本 (官方 Redis hDel), 已购买行保留。
func (s *Service) DeleteDayIntelligence(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role, s.now())
		if err != nil {
			return err
		}
		if !st.Daily.Uploaded {
			return fail(codeBusiness, "缓存不存在，删除失败")
		}
		st.Daily = daily{Sequence: st.Daily.Sequence}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf("intelligence: deleting daily bundle", err)
	}
	return map[string]any{}, nil
}

// DeleteBoughtIntelligence 实现测试路由 POST /api/v5/delete_bought_intelligence。
// 官方 type 1 删 intelligence_type=0 的行, type 2 删 intelligence_type=1 的行;
// 没有任何已购买行时回"数据不存在"。
func (s *Service) DeleteBoughtIntelligence(ctx context.Context, accountID string, userID int64, kind int64) (map[string]any, error) {
	rowType := rowIntelligence
	if kind == 2 {
		rowType = rowTechnique
	}
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role, s.now())
		if err != nil {
			return err
		}
		if len(st.Purchased) == 0 {
			return fail(codeBusiness, "数据不存在")
		}
		st.deletePurchasedType(rowType)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf("intelligence: deleting purchased intelligence", err)
	}
	return map[string]any{}, nil
}

func dailyIndex(items []dailyItem, id string) int {
	id = normalizeID(id)
	for at, item := range items {
		if item.ID == id {
			return at
		}
	}
	return -1
}

// roleBucket 是钱包的角色级币种分桶键。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }
