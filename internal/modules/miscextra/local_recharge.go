package miscextra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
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
}

var localRechargeProducts = []rechargeProduct{
	{id: 1, points: 6, yuanbao: 100, name: "100 元宝"},
	{id: 2, points: 18, yuanbao: 320, name: "320 元宝"},
	{id: 3, points: 60, yuanbao: 1080, name: "1080 元宝"},
	{id: 4, points: 168, yuanbao: 3200, name: "3200 元宝"},
	{id: 5, points: 30, name: "江湖名士", perk: "yueka_expired_time"},
	{id: 124, points: 30, name: "江湖雅士", perk: "yashi_expired_time"},
}

const rechargeProductPrefix = "com.mkjump.fzjha.product"

var localOrderID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

// LocalRechargeCatalog returns the single-player catalog in the game's store shape.
func LocalRechargeCatalog() []map[string]any {
	catalog := make([]map[string]any, 0, len(localRechargeProducts))
	for _, product := range localRechargeProducts {
		description := "单机赠送 · 不扣款"
		if product.perk != "" {
			description = "单机开通 30 天 · 不扣款"
		}
		catalog = append(catalog, map[string]any{
			"id": product.id, "key": rechargeProductPrefix + strconv.FormatInt(product.id, 10),
			"name": product.name, "dsc": description, "price": "免费", "real_price": 0,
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
	return map[string]any{
		"order_id": orderID,
		"key":      productKey,
		"name":     product.name,
		"points":   product.points,
		"yuanbao":  product.yuanbao,
		"days":     perkDays(product),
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
	if product.perk == "" {
		return 0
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
		if product.perk != "" {
			privilege := objectField(objectField(role.Doc, "_shop"), "privilege")
			privilege[product.perk] = max(number(privilege[product.perk]), s.now().Unix()) + perkDays(product)*24*3600
		}
		st.Recharge.LocalOrders[orderID] = product.id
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
