// Package recycle 实现官方活动「画影楼」物品回收（maskitemschange）。
package recycle

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	actName    = "画影楼"
	stateKey   = "_itemRecycle"
	currency   = "zongheng"
	totalLimit = 24
)

type recycleDef struct {
	rid        int
	itemID     string
	costNum    int64
	exchange   int64
	inventory  int64
	dailyLimit int64
}

var defs = []recycleDef{
	{1, "25maskitem01", 1, 2, 3, -1},
	{2, "25znqmask", 1, 2, 3, -1},
	{3, "26cjmask", 1, 2, 3, -1},
	{4, "26znqmask", 1, 2, 3, -1},
}

var byID = func() map[int]recycleDef {
	out := make(map[int]recycleDef, len(defs))
	for _, d := range defs {
		out[d.rid] = d
	}
	return out
}()

type bucket struct {
	Date   string         `json:"date,omitempty"`
	Counts map[string]int `json:"counts"`
}

type state struct {
	Daily bucket `json:"daily"`
	Total bucket `json:"total"`
}

// Module 是画影楼回收域。
type Module struct {
	roles *roledata.Service
	resp  officialapi.Responder
	proto *protocol.Store
	data  *dataver.Counter
	log   *slog.Logger
	now   func() time.Time
}

// New 构造模块。
func New(roles *roledata.Service, proto *protocol.Store, data *dataver.Counter, log *slog.Logger) *Module {
	return &Module{
		roles: roles,
		resp:  officialapi.NewResponder(proto, log),
		proto: proto,
		data:  data,
		log:   log,
		now:   func() time.Time { return time.Now().In(cstZone) },
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "recycle" }

// Migrations 实现 module.Module：状态存角色档。
func (m *Module) Migrations() fs.FS { return nil }

// Register 挂载 2 条官方回收接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	mux.HandleFunc("POST /api/v5/get_recycle_activity_info", m.handleInfo)
	mux.HandleFunc("POST /api/v5/recycle_items", m.handleRecycle)
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST /api/v5/get_recycle_activity_info",
		"POST /api/v5/recycle_items",
	}
}

func (m *Module) load(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	if st.Daily.Counts == nil {
		st.Daily.Counts = map[string]int{}
	}
	if st.Total.Counts == nil {
		st.Total.Counts = map[string]int{}
	}
	return st
}

// cstZone 是项目统一的东八区活动时区。
var cstZone = time.FixedZone("CST", 8*3600)

// gameDay 返回 05:00 分界的活动日 (YYYY-MM-DD)，与 activity/festival 口径一致。
func (m *Module) gameDay() string {
	return m.now().Add(-5 * time.Hour).Format("2006-01-02")
}

func (m *Module) normalize(st *state) {
	today := m.gameDay()
	if st.Daily.Date != today {
		st.Daily = bucket{Date: today, Counts: map[string]int{}}
	}
}

func (m *Module) save(role *roledata.Role, st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (m *Module) handleInfo(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	var data map[string]any
	err := m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := m.load(role)
		m.normalize(&st)
		if err := m.save(role, st); err != nil {
			return err
		}
		list := make([]map[string]any, 0, len(defs))
		for _, d := range defs {
			row := map[string]any{
				"rid":             d.rid,
				"recycleItemId":   d.itemID,
				"recycleNum":      d.costNum,
				"icon":            "Image/UI/StoreUI/xiangzi1.png",
				"obtainNum":       d.exchange,
				"recyclableCount": max(int64(0), d.inventory-int64(st.Total.Counts[strconvItoa(d.rid)])),
			}
			if d.dailyLimit > 0 {
				row["dailyRecycleLimit"] = d.dailyLimit
				row["dailyRecycleCount"] = st.Daily.Counts[strconvItoa(d.rid)]
			}
			list = append(list, row)
		}
		data = map[string]any{
			"act_name":    actName,
			"detail_time": "长期开放",
			"detail_desc": []string{"回收面具，换取纵横", "每种面具可回收 3 次，活动累计上限 24 个纵横"},
			"recycleList": list,
			"currencyInfo": map[string]any{
				"id":               currency,
				"num":              role.Currency(currency),
				"totalObtainLimit": totalLimit,
				"totalObtainCount": st.Total.Counts[currency],
			},
			"retrievalType": 1,
			"dataVer":       m.data.Next(),
		}
		return nil
	})
	if err != nil {
		m.log.Error("loading recycle state", "err", err)
		m.resp.Error(w, r, 1, "获取回收活动失败")
		return
	}
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": data, "rand_t": officialapi.RandT()})
}

func (m *Module) handleRecycle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rid int   `json:"rid"`
		Num int64 `json:"num"`
	}
	if err := m.resp.DecodeJSON(r, &req); err != nil {
		m.resp.Error(w, r, 1, "参数异常")
		return
	}
	def, ok := byID[req.Rid]
	if !ok || req.Num <= 0 {
		m.resp.Error(w, r, 1, "参数异常")
		return
	}

	var data map[string]any
	fail := ""
	err := m.roles.Update(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), func(role *roledata.Role) error {
		st := m.load(role)
		m.normalize(&st)
		key := strconvItoa(def.rid)
		if def.inventory > 0 && int64(st.Total.Counts[key])+req.Num > def.inventory {
			fail = "剩余兑换次数不足，无法兑换！"
			return nil
		}
		if def.dailyLimit > 0 && int64(st.Daily.Counts[key])+req.Num > def.dailyLimit {
			fail = "达到单日兑换限制，无法兑换！"
			return nil
		}
		obtain := def.exchange * req.Num
		totalGot := int64(st.Total.Counts[currency])
		if totalGot >= totalLimit {
			fail = "已达到纵横的活动获得总上限，无法回收！"
			return nil
		}
		if totalGot+obtain > totalLimit {
			obtain = totalLimit - totalGot
		}
		need := def.costNum * req.Num
		if _, err := role.SpendItem(def.itemID, need); err != nil {
			fail = "面具数量不足，无法回收！"
			return nil
		}
		if _, err := role.AddCurrency(currency, obtain, 0); err != nil {
			return err
		}
		st.Total.Counts[key] += int(req.Num)
		st.Total.Counts[currency] += int(obtain)
		st.Daily.Counts[key] += int(req.Num)
		st.Daily.Counts[currency] += int(obtain)
		if err := m.save(role, st); err != nil {
			return err
		}
		data = map[string]any{
			"recycleItem":     map[string]any{"itemId": def.itemID, "num": need},
			"currencyVersion": 0,
			"dataVer":         m.data.Next(),
		}
		return nil
	})
	if err != nil {
		m.log.Error("recycling items", "err", err)
		m.resp.Error(w, r, 1, "回收失败！")
		return
	}
	if fail != "" {
		m.resp.Error(w, r, 1, fail)
		return
	}
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": data, "rand_t": officialapi.RandT()})
}

func strconvItoa(v int) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}
