package dailymisc

import (
	"net/http"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// handleGuidePoint 实现 GET /api/v5/get_guide_task_point。
// 官方 GuidanceTaskController:getUserTaskNumber 只回 data.number。
func (m *Module) handleGuidePoint(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(_ *roledata.Role, st *state) (any, error) {
			return map[string]any{"number": st.Guide.Point}, nil
		})
	})
}

// handleGuideAdd 实现 POST /api/v5/add_guide_task_point。
//
// 官方参数: task_id 必须是字符串, point 必须是 >=0 的数字, 否则 fail("参数错误")。
// 官方 tbl_guidance_record 以 task_id 去重, 重复上报只更新时间、不再加分;
// 这里保持同一语义, 保证任务奖励不会重复发放。
func (m *Module) handleGuideAdd(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		taskID, ok := c.params["task_id"].(string)
		if !ok || taskID == "" {
			return nil, fail("参数错误")
		}
		point, ok := toInt64(c.params["point"])
		if !ok || point < 0 {
			return nil, fail("参数错误")
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			if _, exists := st.Guide.Added[taskID]; !exists {
				st.Guide.Added[taskID] = point
				st.Guide.Point += point
			}
			return map[string]any{"number": st.Guide.Point}, nil
		})
	})
}

// handleDailyPoint 实现 GET /api/v5/get_daily_point。
// 官方 DailyActivityController:getTotalPoint 回 {userid,total_point}。
func (m *Module) handleDailyPoint(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, st *state) (any, error) {
			return map[string]any{
				"userid":      c.userID,
				"total_point": m.dailyPoint(role, st),
			}, nil
		})
	})
}

// handleDailyBoard 实现 GET /api/v5/get_daily_board。
//
// 官方排行榜来自 Redis; 单机只有当前角色, 因此榜单固定一条 (自己),
// 字段照官方 getBoard + 客户端 FlyKiteRankListLayer 的读取契约。
func (m *Module) handleDailyBoard(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, st *state) (any, error) {
			point := m.dailyPoint(role, st)
			mine := map[string]any{
				"userid":      c.userID,
				"sort":        1,
				"grade":       1,
				"name":        roleDisplayName(role),
				"score":       point,
				"daily_point": point,
				"menpai":      roleMenpai(role),
				"yueka":       roleYueka(role),
				"portrait":    role.Int("portrait"),
				"head":        role.Int("head"),
				"title_type":  role.Int("title_type"),
				"title_id":    role.String("title_id"),
				"is_get":      st.dailyIsGet(point),
			}
			return map[string]any{
				"title":  "每日活动积分榜",
				"type":   "daily_board",
				"header": []any{"名次", "昵称", "积分"},
				"body": map[string]any{
					"list": []any{mine},
					"mine": mine,
				},
			}, nil
		})
	})
}

// handleDailyRewardList 实现 GET /api/v5/get_daily_reward_list。
//
// 官方按 tbl_daily_reward 的待领行返回 is_get/last_point/last_sort/current_*;
// 单机没有运营发放的订单表, 因此由每日积分实时推导档位。字段保持官方口径,
// 另附 list/reward_list 供 Python 客户端的面板使用。
func (m *Module) handleDailyRewardList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, st *state) (any, error) {
			point := m.dailyPoint(role, st)
			def, has := st.highestEligibleTier(point)
			if !has {
				if _, claimed := st.bestClaimedTier(); !claimed {
					return nil, fail("积分值未达到1000，无奖励可领。")
				}
			}
			jiangli := map[string]any{}
			reward := []any{}
			lastPoint := int64(0)
			if has {
				lastPoint = def.Need
				for id, num := range def.Items {
					jiangli[id] = num
				}
				for _, label := range def.Labels {
					reward = append(reward, label)
				}
			} else {
				for _, item := range dailyRewards {
					if st.claimedTier(int64(item.Tier)) {
						lastPoint = item.Need
						jiangli = map[string]any{}
						for id, num := range item.Items {
							jiangli[id] = num
						}
						for _, label := range item.Labels {
							reward = append(reward, label)
						}
					}
				}
			}
			isGet := "N"
			if _, claimed := st.bestClaimedTier(); claimed {
				isGet = "Y"
			}
			rows := dailyPanelRows(st, point)
			return map[string]any{
				"is_get":          isGet,
				"last_point":      lastPoint,
				"last_sort":       1,
				"current_renqi":   0,
				"current_sort":    0,
				"jiangli":         jiangli,
				"reward":          reward,
				"act_name":        "每日奖励",
				"detail_desc":     []string{"每日可领取一份日常奖励。"},
				"daily_point":     point,
				"list":            rows,
				"reward_list":     rows,
				"currencyVersion": role.Int("currencyVersion"),
			}, nil
		})
	})
}

func dailyPanelRows(st *state, point int64) []any {
	rows := make([]any, 0, len(dailyRewards))
	for _, def := range dailyRewards {
		stateValue := int64(0)
		if st.claimedTier(int64(def.Tier)) {
			stateValue = 2
		} else if point >= def.Need {
			stateValue = 1
		}
		rewards := make([]any, 0, len(def.Items))
		for id, num := range def.Items {
			rewards = append(rewards, map[string]any{"id": id, "num": num, "number": num})
		}
		jiangli := map[string]any{}
		for id, num := range def.Items {
			jiangli[id] = num
		}
		rows = append(rows, map[string]any{
			"rid": def.Tier, "id": def.Tier, "grade": def.Tier,
			"state": stateValue, "point": def.Need, "need": def.Need,
			"reward": rewards, "rewards": rewards, "jiangli": jiangli,
			"labels": def.Labels,
		})
	}
	return rows
}

// handleDailyClaim 实现 POST /api/v5/get_daily_reward。
//
// 官方要求 trans_id (缺失回 errcode -1), 领取成功只把 is_get 置 Y 并回
// reward_list/jiangli/point。重复领取回 errcode 1。roll_daily_reward 显式
// 回滚后可重新领取 (与官方回滚语义一致, 见 doc.go)。
func (m *Module) handleDailyClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		transID := c.text("trans_id", "")
		if transID == "" {
			return nil, newFail(-1, "invalid param")
		}
		wantTier := c.integer("rid", 0)
		if wantTier == 0 {
			wantTier = c.integer("id", 0)
		}
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			point := m.dailyPoint(role, st)
			if _, claimed := st.bestClaimedTier(); claimed {
				return nil, fail("你没有奖励可领或已经领取。")
			}
			if wantTier > 0 {
				def := dailyRewardByTier(wantTier)
				if def == nil {
					return nil, fail("奖励参数错误")
				}
				if st.claimedTier(wantTier) {
					return nil, fail("你没有奖励可领或已经领取。")
				}
				if point < def.Need {
					return nil, fail("积分值未达到，无奖励可领。")
				}
				return claimDailyReward(role, st, *def, point), nil
			}
			def, ok := st.highestEligibleTier(point)
			if !ok {
				return nil, fail("你没有奖励可领或已经领取。")
			}
			return claimDailyReward(role, st, def, point), nil
		})
	})
}

func claimDailyReward(role *roledata.Role, st *state, def dailyRewardDef, point int64) map[string]any {
	rows := grantDaily(role, def)
	jiangli := map[string]any{}
	for id, num := range def.Items {
		jiangli[id] = num
	}
	st.Daily.Got[strconv.Itoa(def.Tier)] = 1
	return map[string]any{
		"reward_list":     def.Labels,
		"reward":          rows,
		"rewards":         rows,
		"jiangli":         jiangli,
		"point":           def.Need,
		"total_point":     point,
		"msg":             "领取成功",
		"currencyVersion": role.Int("currencyVersion"),
	}
}

// handleDailyRollback 实现 GET /api/v5/roll_daily_reward。
// 官方把当天 is_get=Y 的奖励行改回 N; 这里回滚最近已领的档位。
func (m *Module) handleDailyRollback(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			tier, ok := st.bestClaimedTier()
			msg := "领取状态为还未领取"
			if ok {
				delete(st.Daily.Got, strconv.FormatInt(tier, 10))
				st.Daily.Rolled++
				msg = "回滚成功"
			}
			return map[string]any{
				"state":  0,
				"msg":    msg,
				"rolled": st.Daily.Rolled,
				"list":   dailyPanelRows(st, m.dailyPoint(role, st)),
			}, nil
		})
	})
}

// handleDailyNotice 实现 GET /api/v5/get_daily_Notice。
// 官方回 notice/is_get/jiangli; 另附任务面板字段供客户端使用。
func (m *Module) handleDailyNotice(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, st *state) (any, error) {
			point := m.dailyPoint(role, st)
			isGet := "N"
			if _, claimed := st.bestClaimedTier(); claimed {
				isGet = "Y"
			}
			jiangli := map[string]any{}
			if def, ok := st.highestEligibleTier(point); ok {
				for id, num := range def.Items {
					jiangli[id] = num
				}
			}
			return map[string]any{
				"notice":      "每日任务已刷新，完成可得活跃积分。",
				"is_get":      isGet,
				"jiangli":     jiangli,
				"act_name":    "每日任务",
				"detail_desc": []string{"完成每日任务累积活跃积分。"},
				"is_read":     0,
				"state":       0,
				"task_list":   []any{},
				"list":        []any{},
			}, nil
		})
	})
}
