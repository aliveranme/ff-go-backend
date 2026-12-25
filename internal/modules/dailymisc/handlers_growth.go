package dailymisc

import (
	"encoding/json"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// handleGrowthInfo 实现官方 DailyNewActivityController::getGrowthInfo。
//
// body.requirement 是字符串数组; 目前客户端只请求 homeland / lunjian。
// 官方 homeland 读 tbl_room_person, lunjian 读 Redis 周榜; 本服分别读角色
// 档 Homeland/Homeland.employees 与论剑上周名次。没有全局榜时返回一个
// 不可能满足高名次条件的保守值, 而不是伪造第 1 名。
func (m *Module) handleGrowthInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		raw, ok := c.params["requirement"].([]any)
		if !ok || raw == nil {
			return nil, fail("参数有误！")
		}
		return m.view(c, func(role *roledata.Role, _ *state) (any, error) {
			out := map[string]any{}
			for _, item := range raw {
				typ, _ := item.(string)
				switch typ {
				case "homeland":
					out["homeland"] = homelandGrowth(role)
				case "lunjian":
					out["lunjian"] = lunjianGrowth(role)
				}
			}
			return out, nil
		})
	})
}

func homelandGrowth(role *roledata.Role) any {
	doc, _ := role.Doc["Homeland"].(map[string]any)
	fq, _ := doc["fq"].(map[string]any)
	if len(fq) == 0 {
		return []any{}
	}
	hxID := stringValue(fq["hxId"])
	if hxID == "" {
		hxID = stringValue(fq["fqId"])
	}
	out := map[string]any{"hxId": hxID, "servants": []any{}}
	home, _ := role.Doc["_homeland"].(map[string]any)
	employees, _ := home["employees"].([]any)
	mid := stringValue(fq["mid"])
	counts := map[string]int64{}
	order := make([]string, 0, len(employees))
	for _, raw := range employees {
		employee, _ := raw.(map[string]any)
		// _homeland.employees stores the official tbl_room_person.job as
		// jobType and the home as mid; ignore servants of other homes.
		if mid != "" {
			if employeeMid := stringValue(employee["mid"]); employeeMid != "" && employeeMid != mid {
				continue
			}
		}
		job := stringValue(employee["jobType"])
		if job == "" {
			job = stringValue(employee["job"])
		}
		if job == "" {
			job = stringValue(employee["npcId"])
		}
		if job == "" {
			continue
		}
		if _, seen := counts[job]; !seen {
			order = append(order, job)
		}
		counts[job]++
	}
	rows := make([]any, 0, len(order))
	for _, job := range order {
		rows = append(rows, map[string]any{"job": job, "num": counts[job]})
	}
	out["servants"] = rows
	return out
}

func lunjianGrowth(role *roledata.Role) int64 {
	biwu := map[string]any{}
	switch raw := role.Doc["_biwu"].(type) {
	case map[string]any:
		biwu = raw
	case string:
		_ = json.Unmarshal([]byte(raw), &biwu)
	}
	if rank := intValue(biwu["last_week_sort"]); rank > 0 {
		return rank
	}
	// 官方在玩家未上榜时返回 zCard+1 (参与者数+1); 本服没有全局周榜,
	// 用大值确保未上榜角色不会被误判为满足高名次成长条件。
	return 999999
}

func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return formatInt(int64(v))
	case int64:
		return formatInt(v)
	case int:
		return formatInt(int64(v))
	default:
		return ""
	}
}

func intValue(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case string:
		var out int64
		for _, ch := range strings.TrimSpace(v) {
			if ch < '0' || ch > '9' {
				return 0
			}
			out = out*10 + int64(ch-'0')
		}
		return out
	default:
		return 0
	}
}

func formatInt(v int64) string {
	if v == 0 {
		return "0"
	}
	negative := v < 0
	if negative {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// handleTestNewDailyAward 实现官方测试路由 test_newdaily_award。
//
// 官方把奖励转给硬编码账号 3047217063, 这是官方内部测试数据; 本服没有
// 等价的硬编码账号, 因此只做门禁与形状兼容, 返回 data=false, 不伪造奖励。
func (m *Module) handleTestNewDailyAward(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	c, err := m.newCall(r)
	if err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	_ = c
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    false,
		"rand_t":  officialapi.RandT(),
	})
}

// handleCreateDailyOrder 实现官方 DailyActivityController::createDailyRewardOrder。
// 官方给硬编码 userid=2 写入 tbl_daily_reward 运营订单; 本服没有订单表,
// 每日奖励直接走 get_daily_reward, 这里只记录"已创建"标记防止重复调用。
func (m *Module) handleCreateDailyOrder(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		if _, err := m.newCall(r); err != nil {
			return nil, err
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			if st.DailyOrderCreated {
				return nil, fail("已经存在订单")
			}
			st.DailyOrderCreated = true
			return map[string]any{"msg": "添加領取獎勵订单成功"}, nil
		})
	})
}
