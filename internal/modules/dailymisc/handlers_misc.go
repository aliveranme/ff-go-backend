package dailymisc

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// examPeriod 返回科举的当前发榜周期 (ISO 周)。
func (m *Module) examPeriod() string {
	year, week := m.now().ISOWeek()
	return fmt.Sprintf("%d-W%02d", year, week)
}

func examScheme(role *roledata.Role, examType int64) (string, int64) {
	if examType == 2 {
		tier := int64(16)
		switch flag := role.Int("examFlag"); {
		case flag >= 5:
			tier = 15
		case flag == 4:
			tier = 14
		case flag == 3:
			tier = 13
		case flag == 2:
			tier = 12
		case flag == 1:
			tier = 11
		}
		return fmt.Sprintf("dianshijiangli%d", tier), role.Int("examFlag")
	}
	point := role.Int("examPoint")
	tier := int64(16)
	switch {
	case point >= 95:
		tier = 11
	case point >= 90:
		tier = 12
	case point >= 85:
		tier = 13
	case point >= 80:
		tier = 14
	case point >= 75:
		tier = 15
	}
	return fmt.Sprintf("shengshijiangli%d", tier), point
}

// handleExamReward 实现 POST /api/v5/get_exam_reward。
//
// 官方 ExamController::getExamReward: type/trans_id 缺失回 errcode 3;
// 已有领奖行且 is_get=Y 回 errcode 1 "已经领取奖励"; 应答只带 jiangli
// (rewardScheme 方案 id, 由客户端展示/本地结算)。
func (m *Module) handleExamReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		examType, typeOK := toInt64(c.params["type"])
		transID := c.text("trans_id", "")
		if !typeOK || transID == "" {
			return nil, newFail(3, "请求的参数为空")
		}
		if examType != 1 && examType != 2 {
			return nil, fail("请求的参数为空")
		}
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			key := strconv.FormatInt(examType, 10)
			period := m.examPeriod()
			previous := st.Exam[key]
			if previous.Claimed && previous.Period == period {
				return nil, fail("已经领取奖励")
			}
			scheme, score := examScheme(role, examType)
			st.Exam[key] = examClaim{Scheme: scheme, Claimed: true, Period: period, At: m.unix()}
			return map[string]any{
				"jiangli":  scheme,
				"type":     examType,
				"trans_id": transID,
				"score":    score,
				"msg":      "领取成功",
			}, nil
		})
	})
}

// handleLoginYuanbao 实现 GET /api/v5/get_login_yuanbao。
//
// 官方 LoginYuanbao 按活动配表给属性/币种, 每日一次; 单机没有运营配表,
// 采用 Python 与客户端注释共同记载的样例 exp=10000 / gold=888, 元宝只回
// 真钱包余额 (不凭空加钱)。
func (m *Module) handleLoginYuanbao(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		today := m.day()
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			if st.Login.Last == today {
				return nil, fail("抱歉，今日无奖励可领取")
			}
			exp, gold := int64(10000), int64(888)
			role.SetInt("exp", role.Int("exp")+exp)
			role.SetInt("gold", role.Int("gold")+gold)
			st.Login.Last = today
			st.Login.Got++
			st.Login.Days[today]++
			// 官方 data.item 只回本次增量 (不塞钱包全余额, 否则客户端弹出"元宝+全余额")。
			return map[string]any{
				"item": map[string]any{
					"exp":  exp,
					"gold": gold,
				},
				"attrs": map[string]any{"exp": exp, "gold": gold},
				"name":  "登录奖励",
				"msg":   "登陆奖励已发放",
				"days":  st.Login.Got,
			}, nil
		})
	})
}

// handleGetReward 实现 GET /api/v5/get_reward/{event_type}。
//
// 官方 UserController::getReward 只接受 event_type=2 (微信分享), 每次 +10
// 元宝, 每日 1 次; 非法类型回 errcode -1, 重复回 errcode 6。
func (m *Module) handleGetReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		eventType := c.integer("event_type", 0)
		if eventType != 2 {
			return nil, newFail(-1, "奖励类型错误")
		}
		key := fmt.Sprintf("%d|%s", eventType, m.day())
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			if st.Reward.Uses[key] > 0 {
				return nil, newFail(6, "每天微信分享到朋友圈只能奖励1次，今天已经分享过了。")
			}
			balance, err := m.creditYuanbao(c.ctx, c.account, c.userID, 10,
				"dailymisc:reward:2:"+roleBucket(c.userID)+":"+m.day(), "微信分享奖励")
			if err != nil {
				return nil, err
			}
			st.Reward.Uses[key]++
			return map[string]any{"add_yuanbao": int64(10), "total_yuanbao": balance}, nil
		})
	})
}

// handleMenpaiHongbao 实现 POST /api/v5/get_menpai_hongbao。
//
// 官方 UserController::getHongbaoFromMentor 只接受 type=2, 每日一次;
// 应答 data 本身就是 {属性名=数值} map (客户端逐对 PopText)。
func (m *Module) handleMenpaiHongbao(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		hongbaoType, ok := toInt64(c.params["type"])
		if !ok || hongbaoType != 2 {
			return nil, fail("参数有误！")
		}
		today := m.day()
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			if st.Hongbao[today] != 0 {
				return nil, fail("今日已派发过红包于你，不得再来领取!")
			}
			const prestige = int64(100)
			if _, err := role.AddCurrency("prestige", prestige, 0); err != nil {
				return nil, err
			}
			st.Hongbao[today] = 1
			return map[string]any{"prestige": prestige}, nil
		})
	})
}

// handleDuanwuReward 实现私服遗留 GET /api/v5/can_get_duanwu_reward。
func (m *Module) handleDuanwuReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(_ *roledata.Role, st *state) (any, error) {
			got := st.Boat.Got["duanwu"] != 0
			content := strings.Join([]string{
				"NOR龙舟大赛奖励预览",
				"HIG门派积分第1名NOR：潜能 1000",
				"HIG门派积分第2-3名NOR：潜能 800",
				"HIG门派积分第4-10名NOR：潜能 500",
			}, "?")
			isGet := "Y"
			canGet := int64(0)
			if !got {
				isGet = "N"
				canGet = 1
			}
			return map[string]any{
				"content": content,
				"jiangli": map[string]any{
					"shuxing": map[string]any{"pot": 1000},
					"daoju":   map[string]any{},
				},
				"is_get":  isGet,
				"can_get": canGet,
			}, nil
		})
	})
}

// handleBoatPoint 实现 POST /api/v5/update_boat_point。
//
// 官方 DuanwuController 校验活动时间/天数 (errcode 2), 分数上限 9999,
// 门派 tianshan/lingjiugong/xiaoyao 归并为 tianshan; 当日按最高分计增量。
func (m *Module) handleBoatPoint(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		menpai := c.text("menpai", "youxia")
		point, pointOK := toInt64(c.params["point"])
		_, timeOK := toInt64(c.params["time"])
		if !pointOK || !timeOK || point <= 0 {
			return nil, fail("请求参数为空")
		}
		if point > 9999 {
			return nil, fail("分数异常，上传失败")
		}
		switch menpai {
		case "tianshan", "lingjiugong", "xiaoyao":
			menpai = "tianshan"
		}
		today := m.day()
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			if st.Boat.Today != today && len(st.Boat.Days) >= 7 {
				return nil, newFail(2, "你已经参加了7天，不能再玩了")
			}
			if st.Boat.Today != today {
				st.Boat.Today = today
				st.Boat.TodayPoint = 0
				st.Boat.Days = append(st.Boat.Days, today)
			}
			if point > st.Boat.TodayPoint {
				delta := point - st.Boat.TodayPoint
				st.Boat.Score[menpai] += delta
				st.MenpaiScore[menpai] += delta
				st.Boat.TodayPoint = point
			}
			st.Boat.Times++
			return map[string]any{
				"point":        point,
				"menpai":       menpai,
				"score":        st.Boat.Score[menpai],
				"times":        st.Boat.Times,
				"participated": len(st.Boat.Days),
			}, nil
		})
	})
}

// handleSachetList 实现 GET /api/v5/get_sachet_attic_list/{activity_id}。
//
// 官方 SachetAttic 由运营配表 activity_id+"_config" 生成货架; Go 侧没有
// 该配表, 因此按官方字段壳返回空货架 + 真实香囊数量 (见 doc.go 差异)。
func (m *Module) handleSachetList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		activityID := c.request.PathValue("activity_id")
		if activityID == "" {
			activityID = c.text("activity_id", "")
		}
		if activityID == "" {
			return nil, fail("参数出错")
		}
		return m.view(c, func(role *roledata.Role, _ *state) (any, error) {
			return map[string]any{
				"action_id":       activityID,
				"activity_id":     activityID,
				"name":            "香囊秘阁",
				"detail_desc":     []string{"消耗香囊可兑换阁中珍宝。", "每日可兑换次数有限。"},
				"currency_name":   "香囊",
				"currency_number": role.Int("xiangnang"),
				"help_text":       "香囊可通过节日活动获得。",
				"exchange_list":   []any{},
				"rewards":         []any{},
				"list":            []any{},
			}, nil
		})
	})
}

// handleSachetExchange 实现 POST /api/v5/exchange_award_to_sachet。
// 官方要求 activity_id + reward_id; 香囊不足回 errcode 1。没有官方货架配表,
// 因此不做任何扣减/发放, 只回官方错误 (绝不伪造成功)。
func (m *Module) handleSachetExchange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		activityID := c.text("activity_id", "")
		_, rewardOK := toInt64(c.params["reward_id"])
		if activityID == "" || !rewardOK {
			return nil, fail("参数错误")
		}
		return m.mutate(c, func(role *roledata.Role, _ *state) (any, error) {
			if role.Int("xiangnang") <= 0 {
				return nil, fail("你没有香囊，无法兑换")
			}
			return nil, fail("兑换奖励不存在")
		})
	})
}

// handleLegacyTreasureShop 实现私服遗留 GET /api/v5/get_lottery_treasure_exchange_shop。
// Python 侧 ENABLE_LEGACY_DUOBAO_EXCHANGE=False: 官方没有夺宝兑换货架配表,
// 新入口归 activity 模块的 get_lottery_treasure_list。
func (m *Module) handleLegacyTreasureShop(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(_ *call) (any, error) {
		return nil, fail("旧版夺宝兑换商店缺少官方货架配置，已停用")
	})
}

// handleLegacyTreasureExchange 实现私服遗留 POST /api/v5/lottery_treasure_exchange_goods。
func (m *Module) handleLegacyTreasureExchange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(_ *call) (any, error) {
		return nil, fail("旧版夺宝兑换商店缺少官方货架配置，已停用")
	})
}

// zhaoMatterItems 是官方 skill/breakThroughItems.lua 的全部续卷 id
// (skillUpItem01..24)。续卷在 monetarymanagement.lua 中是服务器货币,
// 余额落在角色档顶层字段, 不在背包物品容器里。
var zhaoMatterItems = []string{
	"skillUpItem01", "skillUpItem02", "skillUpItem03", "skillUpItem04",
	"skillUpItem05", "skillUpItem06", "skillUpItem07", "skillUpItem08",
	"skillUpItem09", "skillUpItem10", "skillUpItem11", "skillUpItem12",
	"skillUpItem13", "skillUpItem14", "skillUpItem15", "skillUpItem16",
	"skillUpItem17", "skillUpItem18", "skillUpItem19", "skillUpItem20",
	"skillUpItem21", "skillUpItem22", "skillUpItem23", "skillUpItem24",
}

// handleZhaoMatters 实现 POST /api/v5/get_zhao_upgrade_matters。
// 官方只返回 num>0 的续卷，客户端按 id 从 breakThroughItems.lua 取名称。
func (m *Module) handleZhaoMatters(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, _ *state) (any, error) {
			rows := make([]any, 0, len(zhaoMatterItems))
			for _, id := range zhaoMatterItems {
				num := role.Currency(id)
				if num <= 0 {
					continue
				}
				rows = append(rows, map[string]any{
					"id":   id,
					"name": id,
					"dsc":  "",
					"type": "",
					"num":  num,
				})
			}
			version := role.Int("currencyVersion")
			if version <= 0 {
				version = 1
			}
			return map[string]any{
				"matters_list":    rows,
				"currencyVersion": version,
			}, nil
		})
	})
}

// handleMartialCurrency 实现 POST /api/v5/get_martial_upgrade_currency。
// 客户端用 .. 拼串, 四个币种一个都不能缺。
func (m *Module) handleMartialCurrency(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		_, ok := toInt64(c.params["currencyVersion"])
		if !ok {
			return nil, fail("参数出错")
		}
		return m.view(c, func(role *roledata.Role, _ *state) (any, error) {
			out := map[string]any{}
			for _, name := range []string{"amartial", "bmartial", "cmartial", "dmartial"} {
				out[name] = role.Int(name)
			}
			out["currencyVersion"] = role.Int("currencyVersion")
			return out, nil
		})
	})
}
