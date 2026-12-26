package miscextra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

type rechargeProduct struct {
	id      int64
	points  int64
	yuanbao int64
	name    string
	perk    string
	days    int64
}

var localRechargeProducts = []rechargeProduct{
	{id: 1, points: 6, yuanbao: 100, name: "100 元宝"},
	{id: 2, points: 18, yuanbao: 320, name: "320 元宝"},
	{id: 3, points: 60, yuanbao: 1080, name: "1080 元宝"},
	{id: 4, points: 168, yuanbao: 3200, name: "3200 元宝"},
	{id: 5, points: 30, name: "江湖名士", perk: "yueka_expired_time", days: 30},
	{id: 124, points: 30, name: "江湖雅士", perk: "yashi_expired_time", days: 30},
	{id: 102, points: 18, name: "观影堂特权", perk: "viewing_privilege", days: 14},
	// 百锻阁/ MingShiLoginPZ 宝物页：官方 18 元解锁页（岁淬巧器 product109 / 岁淬长兵 product123）。
	{id: 109, points: 18, name: "岁淬巧器宝物", perk: "festival_paid_page"},
	{id: 123, points: 18, name: "岁淬长兵宝物", perk: "festival_paid_page"},
}

const rechargeProductPrefix = "com.mkjump.fzjha.product"

var localOrderID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

// LocalRechargeCatalog returns the single-player yuanbao catalog in the game's
// store shape. Identity perks are bought from their own panels and do not
// appear in the yuanbao recharge list.
func LocalRechargeCatalog() []map[string]any {
	catalog := make([]map[string]any, 0, len(localRechargeProducts))
	for _, product := range localRechargeProducts {
		if product.perk != "" {
			continue
		}
		catalog = append(catalog, map[string]any{
			"id": product.id, "key": rechargeProductPrefix + strconv.FormatInt(product.id, 10),
			"name": product.name, "dsc": "", "price": "免费", "real_price": 0,
			"yuanbao": product.yuanbao,
		})
	}
	return catalog
}

type localRechargeRequest struct {
	Product string `json:"product"`
	OrderID string `json:"order_id"`
}

// RegisterLocalRecharge exposes the loopback-only virtual purchase API.
func (m *Module) RegisterLocalRecharge(mux *http.ServeMux, activeRole func(context.Context, string) (int64, error)) {
	mux.HandleFunc("GET /local/recharge", m.rechargeFromLoopback(func(w http.ResponseWriter, r *http.Request, accountID string) {
		ctx := r.Context()
		userID, err := activeRole(ctx, accountID)
		if err != nil {
			m.log.ErrorContext(ctx, "reading active recharge role", "error", err)
			m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "无法读取当前角色"})
			return
		}
		if userID <= 0 {
			m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "请先进入游戏并创建角色"})
			return
		}
		role, err := m.service.roles.Load(ctx, accountID, userID)
		if err != nil {
			if !errors.Is(err, roledata.ErrNotFound) {
				m.log.ErrorContext(ctx, "reading recharge role", "error", err)
			}
			m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "请先进入游戏并创建角色"})
			return
		}
		m.resp.Plain(w, map[string]any{"errcode": 0, "data": map[string]any{
			"userid": strconv.FormatInt(userID, 10),
			"name":   role.String("name"),
			"list":   LocalRechargeCatalog(),
		}})
	}))
	mux.HandleFunc("POST /local/recharge", m.rechargeFromLoopback(m.handleLocalRecharge))
}

func (m *Module) rechargeFromLoopback(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		remote, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !remote.Addr().Unmap().IsLoopback() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		accountID := strings.TrimSpace(r.Header.Get("uuid"))
		if accountID == "" {
			m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "请先进入游戏并创建角色"})
			return
		}
		next(w, r, accountID)
	}
}

func (m *Module) handleLocalRecharge(w http.ResponseWriter, r *http.Request, accountID string) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "请先进入角色"})
		return
	}
	var request localRechargeRequest
	err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 4<<10), &request, json.RejectUnknownMembers(true))
	if err != nil || !localOrderID.MatchString(request.OrderID) {
		m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "充值参数无效"})
		return
	}
	receipt, handled, err := m.service.GrantLocalRecharge(r.Context(), accountID, userID, request.OrderID, request.Product)
	if err != nil {
		message := "充值失败，请重试"
		switch {
		case errors.Is(err, roledata.ErrNotFound):
			message = "角色不存在"
		case errors.Is(err, wallet.ErrIdempotencyConflict):
			message = "订单与商品不匹配"
		default:
			m.log.ErrorContext(r.Context(), "local recharge failed", "error", err)
		}
		m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": message})
		return
	}
	if !handled {
		m.resp.Plain(w, map[string]any{"errcode": 1, "errmsg": "此商品暂无单机配置"})
		return
	}
	receipt["status"] = "completed"
	m.resp.Plain(w, map[string]any{"errcode": 0, "data": receipt})
}

// GrantLocalRecharge 是支付短路/本地充值共用的业务入口。
//
// orderID 为空时生成一次性订单号；客户端重试带同一 orderID 时按角色档里的
// LocalOrders 幂等回放，不会重复加元宝/续期。
func (s *Service) GrantLocalRecharge(ctx context.Context, accountID string, userID int64, orderID, productKey string) (map[string]any, bool, error) {
	product, ok := findLocalRechargeProduct(productKey)
	if !ok {
		return nil, false, nil
	}
	orderID = strings.TrimSpace(orderID)
	// 元宝包必须由客户端上送唯一 order_id/trans_id（TransCheck 已有该能力），
	// 缺失流水直接拒绝，避免重试/重复点按凭空增发（G7-488）。
	if orderID == "" && product.yuanbao > 0 {
		return nil, true, fmt.Errorf("miscextra: yuanbao recharge requires an order id")
	}
	if orderID == "" {
		generated, err := newLocalOrderID()
		if err != nil {
			return nil, true, err
		}
		orderID = generated
	}
	if !localOrderID.MatchString(orderID) {
		return nil, true, fmt.Errorf("miscextra: invalid local order id")
	}
	if userID <= 0 {
		return nil, true, roledata.ErrNotFound
	}
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	if err := s.completeLocalRecharge(ctx, id, orderID, product); err != nil {
		return nil, true, err
	}
	extra := map[string]any{}
	if product.perk == "festival_paid_page" && s.paidPageUnlock != nil {
		unlocked, err := s.paidPageUnlock(ctx, accountID, userID, productKey)
		if err != nil {
			return nil, true, fmt.Errorf("miscextra: unlocking paid activity page: %w", err)
		}
		for key, value := range unlocked {
			extra[key] = value
		}
	}
	return map[string]any{
		"order_id": orderID,
		"key":      productKey,
		"name":     product.name,
		"points":   product.points,
		"yuanbao":  product.yuanbao,
		"days":     perkDays(product),
		"unlocked": extra,
	}, true, nil
}

// RechargeTotal 返回角色累计充值点数 (元)，供活动/首充门槛使用。
func (s *Service) RechargeTotal(ctx context.Context, accountID string, userID int64) (int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return 0, err
	}
	st, err := loadState(role)
	if err != nil {
		return 0, err
	}
	return st.Recharge.TotalRecharge, nil
}

func newLocalOrderID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("miscextra: generating order id: %w", err)
	}
	return "ffpay_" + hex.EncodeToString(buf), nil
}

func perkDays(product rechargeProduct) int64 {
	if product.perk == "" || product.perk == "festival_paid_page" {
		return 0
	}
	if product.days > 0 {
		return product.days
	}
	return 30
}

func findLocalRechargeProduct(key string) (rechargeProduct, bool) {
	for _, prefix := range []string{rechargeProductPrefix, "com.mkjump.mud.product"} {
		raw, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		for _, product := range localRechargeProducts {
			if raw == strconv.FormatInt(product.id, 10) {
				return product, true
			}
		}
	}
	return rechargeProduct{}, false
}

func (s *Service) completeLocalRecharge(ctx context.Context, id roledata.Identity, orderID string, product rechargeProduct) error {
	return s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return err
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if previous, ok := st.Recharge.LocalOrders[orderID]; ok {
			if previous != product.id {
				return wallet.ErrIdempotencyConflict
			}
			return nil
		}
		if product.yuanbao > 0 {
			result, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
				IdempotencyKey: fmt.Sprintf("local-recharge:%q:%d:%s", id.AccountID, id.UserID, orderID),
				AccountID:      id.AccountID, Currency: wallet.AccountCurrency,
				Amount: product.yuanbao, Reference: "local-recharge",
			})
			if err != nil {
				return err
			}
			if result.Replayed {
				return nil
			}
			if result.Delta != product.yuanbao {
				return errors.New("local recharge exceeds wallet limit")
			}
			role.SetInt("currencyVersion", max(economy.DefaultCurrencyVersion, currencyVersion(role))+1)
		}
		if product.perk == "viewing_privilege" {
			viewing := objectField(objectField(role.Doc, "_misc"), "viewing")
			base := max(number(viewing["privilegeExpired"]), s.now().Unix())
			viewing["privilegeExpired"] = base + perkDays(product)*86400
			viewing["buyTimes"] = number(viewing["buyTimes"]) + 1
			if st.Recharge.ViewingCompensated == nil {
				st.Recharge.ViewingCompensated = map[string]int64{}
			}
			st.Recharge.ViewingCompensated[orderID] = 1
		} else if product.perk != "" {
			privilege := objectField(objectField(role.Doc, "_shop"), "privilege")
			privilege[product.perk] = max(number(privilege[product.perk]), s.now().Unix()) + perkDays(product)*24*3600
		}
		st.Recharge.LocalOrders[orderID] = product.id
		if product.points > 0 {
			// 累充/累消面板 (叠金 daily、totalPay1) 与累计额同账累加；按自然日保留 90 天。
			if st.Recharge.Daily == nil {
				st.Recharge.Daily = map[string]int64{}
			}
			day := s.now().Format("20060102")
			st.Recharge.Daily[day] += product.points
			if len(st.Recharge.Daily) > 90 {
				keys := make([]string, 0, len(st.Recharge.Daily))
				for key := range st.Recharge.Daily {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys[:len(keys)-90] {
					delete(st.Recharge.Daily, key)
				}
			}
		}
		st.Recharge.TotalRecharge += product.points
		if err := saveState(role, st); err != nil {
			return err
		}
		return tx.Save(ctx, role)
	})
}

func objectField(parent map[string]any, key string) map[string]any {
	if child, ok := parent[key].(map[string]any); ok && child != nil {
		return child
	}
	child := map[string]any{}
	parent[key] = child
	return child
}

const viewingCompensationVersion int64 = 2

// CompensateLegacyViewing 把旧版本 4 天观影堂订单补成 14 天。
//
// v2 迁移：此前一版误把“所有 102 订单”都当成旧 4 天订单，导致 14 天新订单
// 也被额外加了 10 天；这里按当前剩余时长与购买次数反推出 14 天订单数并扣回，
// 首次迁移则按旧 4 天订单数补 +10 天/单。结果记录版本号并幂等。
func (s *Service) CompensateLegacyViewing(ctx context.Context, accountID string, userID int64) error {
	if s == nil || s.roles == nil {
		return nil
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil
		}
		return err
	}
	st, err := loadState(role)
	if err != nil {
		return err
	}
	if st.Recharge.ViewingCompensationVer >= viewingCompensationVersion {
		needs := false
		for orderID, productID := range st.Recharge.LocalOrders {
			if productID != 102 {
				continue
			}
			if _, ok := st.Recharge.ViewingCompensated[orderID]; !ok {
				needs = true
				break
			}
		}
		if !needs {
			return nil
		}
	}
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if st.Recharge.ViewingCompensationVer >= viewingCompensationVersion {
			now := s.now().Unix()
			viewing := objectField(objectField(role.Doc, "_misc"), "viewing")
			expiry := max(number(viewing["privilegeExpired"]), now)
			changed := false
			for orderID, productID := range st.Recharge.LocalOrders {
				if productID != 102 {
					continue
				}
				if _, ok := st.Recharge.ViewingCompensated[orderID]; ok {
					continue
				}
				expiry = max(expiry, now) + 10*86400
				st.Recharge.ViewingCompensated[orderID] = 1
				changed = true
			}
			if !changed {
				return nil
			}
			viewing["privilegeExpired"] = expiry
			return saveState(role, st)
		}

		now := s.now().Unix()
		viewing := objectField(objectField(role.Doc, "_misc"), "viewing")
		expiry := number(viewing["privilegeExpired"])
		buyTimes := number(viewing["buyTimes"])
		if buyTimes <= 0 {
			for _, productID := range st.Recharge.LocalOrders {
				if productID == 102 {
					buyTimes++
				}
			}
		}
		remainingDays := float64(max(expiry-now, 0)) / 86400
		if len(st.Recharge.ViewingCompensated) == 0 {
			// 首次迁移：剩余时长 = 4*旧单 + 14*新单；NEW 单理论为 0。
			count14 := int64(math.Round((remainingDays - 4*float64(buyTimes)) / 10))
			if count14 < 0 {
				count14 = 0
			}
			if count14 > buyTimes {
				count14 = buyTimes
			}
			legacy := buyTimes - count14
			if legacy > 0 {
				expiry = max(expiry, now) + legacy*10*86400
			}
		} else {
			// 修复旧迁移：它给所有订单都加了 10 天；剩余时长 = 14*订单 + 10*旧单
			// 的相对关系可用 14天订单数反推多补的 10 天。
			count14 := int64(math.Round((remainingDays - 14*float64(buyTimes)) / 10))
			if count14 < 0 {
				count14 = 0
			}
			if count14 > buyTimes {
				count14 = buyTimes
			}
			if count14 > 0 {
				expiry -= count14 * 10 * 86400
				if expiry < now {
					expiry = now
				}
			}
		}
		for orderID, productID := range st.Recharge.LocalOrders {
			if productID == 102 {
				st.Recharge.ViewingCompensated[orderID] = 1
			}
		}
		viewing["privilegeExpired"] = expiry
		st.Recharge.ViewingCompensationVer = viewingCompensationVersion
		return saveState(role, st)
	})
}

// RechargeDaily 返回按自然日累计的充值额 (YYYYMMDD → 元)，供叠金活动计算达标天数。
func (s *Service) RechargeDaily(ctx context.Context, accountID string, userID int64) (map[string]int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(st.Recharge.Daily))
	for day, value := range st.Recharge.Daily {
		out[day] = value
	}
	return out, nil
}
