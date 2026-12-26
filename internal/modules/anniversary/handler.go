package anniversary

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

func (m *Module) handleInfo(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if userID <= 0 {
		m.resp.Error(w, r, 1, "获取登录奖励失败")
		return
	}
	var payload map[string]any
	err := m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		m.dailyRecord(&st, m.gameDay())
		m.unlock(&st, int(role.Int("lv")))
		if err := saveState(role, st); err != nil {
			return err
		}
		payload = m.infoData(st)
		return nil
	})
	if err != nil {
		m.log.Error("loading anniversary state", "err", err)
		m.resp.Error(w, r, 1, "获取登录奖励失败")
		return
	}
	payload["dataVer"] = m.now().UnixMilli()
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": payload, "rand_t": officialapi.RandT()})
}

func (m *Module) handleClaimAll(w http.ResponseWriter, r *http.Request) {
	params := m.params(r)
	isEmail := intParam(params, "isEmail", 0) == 1
	claimType := intParam(params, "type", 1)

	var data map[string]any
	failCode, failMessage := 0, ""
	err := m.roles.Update(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), func(role *roledata.Role) error {
		st := loadState(role)
		m.dailyRecord(&st, m.gameDay())
		m.unlock(&st, int(role.Int("lv")))

		if claimType == 1 {
			n := st.Cyclic.Claimable
			if n <= 0 {
				failCode, failMessage = 1, "暂无可领取的奖励"
				return nil
			}
			items := make([]mailbox.SystemItem, 0, len(cyclicRewards))
			for _, reward := range cyclicRewards {
				items = append(items, mailbox.SystemItem{
					ID:  reward["goodsId"].(string),
					Num: int64(reward["num"].(int)) * int64(n),
				})
			}
			reward, err := m.grant(r.Context(), role, officialapi.AccountID(r), officialapi.UserID(r), items, isEmail)
			if err != nil {
				failCode, failMessage = 1, "奖励领取失败"
				return nil
			}
			st.Cyclic.Claimed += n
			st.Cyclic.Claimable = 0
			if err := saveState(role, st); err != nil {
				return err
			}
			data = map[string]any{
				"reward":          reward,
				"currencyVersion": 0,
				"receivedCount":   st.Cyclic.Claimed,
				"availableCount":  0,
			}
			if isEmail {
				data["msg"] = "道具已通过江湖游驿发放，请前往领取。"
			}
			return nil
		}

		fields := map[string]int{}
		var items []mailbox.SystemItem
		index := map[string]int{}
		for _, pool := range cumulativePools {
			for _, row := range pool.rows {
				day, rewardID := row[0], row[1]
				key := field(pool.id, day)
				if st.Cumulative[key] != 1 {
					continue
				}
				fields[key] = 2
				def := rewards[rewardID]
				if at, ok := index[def.goods]; ok {
					items[at].Num += def.num
				} else {
					index[def.goods] = len(items)
					items = append(items, mailbox.SystemItem{ID: def.goods, Num: def.num})
				}
			}
		}
		if len(fields) == 0 || len(items) == 0 {
			failCode, failMessage = 1, "暂无可领取的奖励"
			return nil
		}
		reward, err := m.grant(r.Context(), role, officialapi.AccountID(r), officialapi.UserID(r), items, isEmail)
		if err != nil {
			failCode, failMessage = 1, "奖励领取失败"
			return nil
		}
		for key := range fields {
			st.Cumulative[key] = 2
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{"reward": reward, "currencyVersion": 0}
		if isEmail {
			data["msg"] = "道具已通过江湖游驿发放，请前往领取。"
		}
		return nil
	})
	if err != nil {
		m.log.Error("claiming anniversary reward", "err", err)
		m.resp.Error(w, r, 1, "奖励领取失败")
		return
	}
	if failCode != 0 {
		m.resp.Error(w, r, failCode, failMessage)
		return
	}
	data["dataVer"] = m.now().UnixMilli()
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": data, "rand_t": officialapi.RandT()})
}

func (m *Module) handleClaimSingle(w http.ResponseWriter, r *http.Request) {
	params := m.params(r)
	isEmail := intParam(params, "isEmail", 0) == 1
	poolID := intParam(params, "poolId", 0)
	day := intParam(params, "day", 0)

	var data map[string]any
	failCode, failMessage := 0, ""
	err := m.roles.Update(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), func(role *roledata.Role) error {
		st := loadState(role)
		m.dailyRecord(&st, m.gameDay())
		m.unlock(&st, int(role.Int("lv")))

		key := field(poolID, day)
		if st.Cumulative[key] != 1 {
			failCode, failMessage = 1, "奖励不可领取"
			return nil
		}
		var def rewardDef
		found := false
		for _, pool := range cumulativePools {
			if pool.id != poolID {
				continue
			}
			for _, row := range pool.rows {
				if row[0] == day {
					def = rewards[row[1]]
					found = true
					break
				}
			}
		}
		if !found {
			failCode, failMessage = 1, "奖励不存在"
			return nil
		}
		reward, err := m.grant(r.Context(), role, officialapi.AccountID(r), officialapi.UserID(r),
			[]mailbox.SystemItem{{ID: def.goods, Num: def.num}}, isEmail)
		if err != nil {
			failCode, failMessage = 1, "奖励领取失败"
			return nil
		}
		st.Cumulative[key] = 2
		if err := saveState(role, st); err != nil {
			return err
		}
		data = map[string]any{"reward": reward, "currencyVersion": 0}
		if isEmail {
			data["msg"] = "道具已通过江湖游驿发放，请前往领取。"
		}
		return nil
	})
	if err != nil {
		m.log.Error("claiming single anniversary reward", "err", err)
		m.resp.Error(w, r, 1, "奖励领取失败")
		return
	}
	if failCode != 0 {
		m.resp.Error(w, r, failCode, failMessage)
		return
	}
	data["dataVer"] = m.now().UnixMilli()
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": data, "rand_t": officialapi.RandT()})
}

// grant 解析商品键 → 真 itemId/货币后落账:
//   - accpoint/characterPoint 暂无拳脚所属域接口, 暂以真 itemId 入物品账 (已记录待接线);
//   - yuanbao 走邮箱(钱包账本), 不在角色档另记影子余额;
//   - 角色级货币 (yinpiao/jinchanzhu/ningshendan/gold) 写角色档货币字段;
//   - 普通物品入背包; isEmail=true 时所有非属性奖励走江湖游驿。
func (m *Module) grant(ctx context.Context, role *roledata.Role, accountID string, userID int64, items []mailbox.SystemItem, isEmail bool) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	mailItems := make([]mailbox.SystemItem, 0, len(items))
	for _, item := range items {
		itemID := resolveItemID(item.ID)
		num := item.Num
		if num <= 0 {
			continue
		}
		switch itemID {
		case "accpoint", "characterPoint":
			// 拳脚本域无对外接口且本模块未注入拳脚账; 不越域写 _fist,
			// 暂以真 itemId 走物品账, 待组合根提供拳脚发放接口 (已记录)。
			role.AddItem(itemID, num)
		case "yuanbao":
			if m.mail == nil {
				return nil, errMissingWallet
			}
			mailItems = append(mailItems, mailbox.SystemItem{ID: itemID, Num: num, Currency: true})
		default:
			if _, isCurr := roleCurrencies[itemID]; isCurr {
				if isEmail && m.mail != nil {
					mailItems = append(mailItems, mailbox.SystemItem{ID: itemID, Num: num, Currency: true})
				} else if _, err := role.AddCurrency(itemID, num, 0); err != nil {
					return nil, err
				}
				break
			}
			if isEmail && m.mail != nil {
				mailItems = append(mailItems, mailbox.SystemItem{ID: itemID, Num: num})
			} else {
				role.AddItem(itemID, num)
			}
		}
		out = append(out, map[string]any{"id": item.ID, "itemId": itemID, "num": num})
	}
	if len(mailItems) > 0 {
		body := mailBody
		if !isEmail {
			body = "少侠，这是您本次活动的奖励，请注意查收。"
		}
		if _, err := m.mail.Deliver(ctx, accountID, userID, mailTitle, body, mailItems); err != nil {
			return nil, err
		}
		if isEmail {
			return []map[string]any{}, nil
		}
	}
	return out, nil
}

// errMissingWallet 表示模块未注入邮箱/钱包链路, 无法安全发放元宝。
var errMissingWallet = errors.New("anniversary: mailbox wallet channel is required for yuanbao rewards")

func (m *Module) infoData(st state) map[string]any {
	cumulative := make([]map[string]any, 0, len(cumulativePools))
	for _, pool := range cumulativePools {
		rows := make([]map[string]any, 0, len(pool.rows))
		for _, row := range pool.rows {
			day, rewardID := row[0], row[1]
			def := rewards[rewardID]
			rows = append(rows, map[string]any{
				"goodsId": def.goods,
				"num":     def.num,
				"day":     day,
				"state":   st.Cumulative[field(pool.id, day)],
			})
		}
		cumulative = append(cumulative, map[string]any{
			"poolId":   pool.id,
			"poolType": 2,
			"name":     pool.name,
			"text":     "玩家角色等级需达到：" + strconv.Itoa(pool.level) + "级以上，方可领取",
			"rewards":  rows,
		})
	}
	return map[string]any{
		"act_name":      actName,
		"detail_time":   "长期开放",
		"detail_desc":   []string{"每日登录累计天数，领取循环与累计奖励", "等级不足时奖励保留，达标后可一次性领取"},
		"loginDayCount": st.Days,
		"cyclic_pools": map[string]any{
			"poolId":          1,
			"poolType":        1,
			"name":            "日曦之礼",
			"text":            "玩家角色等级需达到：50级以上，方可领取\n\n未满足等级条件前，奖励会保留。在活动结束前，达到奖池所需等级要求，可一次性领取。",
			"rewards":         cyclicRewards,
			"totalCount":      cyclicMax,
			"receivedCount":   st.Cyclic.Claimed,
			"availableCount":  st.Cyclic.Claimable,
			"accumulateCount": st.Cyclic.Accumulate,
		},
		"cumulative_pools": cumulative,
	}
}
