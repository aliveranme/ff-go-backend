package dailymisc

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/challengemap"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

var servantStatus = map[string]int64{"naoshi": 1, "leave": 0, "wild": 2}

// handleServantChange 实现 POST /api/v5/make_servant_change。
// 客户端 TestLayer 传 mid + rwId + type (naoshi/leave/wild), 只判 errcode。
func (m *Module) handleServantChange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		mid := c.text("mid", "")
		rwID := c.text("rwId", c.text("rwid", ""))
		typ := c.text("type", "")
		status, ok := servantStatus[typ]
		if mid == "" || !ok {
			return nil, fail("仆人状态参数有误")
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Servant[mid] = servantState{
				Status: status,
				RwID:   rwID,
				Time:   c.integer("time", 0),
				At:     m.unix(),
			}
			return map[string]any{"mid": mid, "rwId": rwID, "type": typ, "status": status}, nil
		})
	})
}

// handleSoleTitle 实现 GET /api/v5/set_sole_title (调试入口)。
// 官方 GroupController 委托 MemberIntimacy::setSoleTitle; 这里记下唯一头衔标记。
func (m *Module) handleSoleTitle(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			before := role.String("soleTitle")
			role.SetInt("soleTitle", 1)
			st.Title["sole"] = 1
			return map[string]any{"sole_title": 1, "before": before}, nil
		})
	})
}

// handleAddHomeBW 实现 POST /api/v5/add_homebw。
// 官方在 2020-03-10 23:59:59 之后直接 success() 且不改档; 这里保留同一时间闸门。
func (m *Module) handleAddHomeBW(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		bwid := c.text("bwid", c.text("bwId", ""))
		number, ok := toInt64(c.params["number"])
		if bwid == "" || !ok {
			return nil, fail("参数有误")
		}
		if number > 14 {
			number = 14
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			// 官方截止时间以服务器本地时间字符串比较, 等价于本地 2020-03-10 23:59:59。
			if m.unix() > 1583855999 {
				return map[string]any{"bwid": bwid, "number": st.HomeBW[bwid]}, nil
			}
			st.HomeBW[bwid] += number
			return map[string]any{"bwid": bwid, "number": st.HomeBW[bwid]}, nil
		})
	})
}

// handleAddMoneyCeiling 实现 POST /api/v5/add_money_ceiling。
func (m *Module) handleAddMoneyCeiling(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		number := c.integer("number", 0)
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			if number > 0 {
				st.MoneyCeiling += number
			}
			return map[string]any{
				"number":        st.MoneyCeiling,
				"money_ceiling": st.MoneyCeiling,
			}, nil
		})
	})
}

// handleAddProp 实现 POST /api/v5/add_prop（GM「添加自创武学道具」）。
// 创作/改良道具的唯一账本是 `_misc.prop`，与 inheritskin 的 get_propList /
// use_create_prop / use_improve_prop 共用；旧 dailymisc 私有 Prop 只镜像。
// propId 必须命中官方 propMap；负数扣减最低钳制到 0（Python add_props 口径）。
func (m *Module) handleAddProp(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		propID := strings.TrimSpace(c.text("prop", c.text("propId", "")))
		if propID == "" {
			return nil, fail("参数有误")
		}
		if m.propValidator != nil && !m.propValidator(propID) {
			return nil, fail("不是自创武学道具：" + propID)
		}
		count := c.integer("count", 0)
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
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
			// 以真账本当前值为准，避免与其它模块写入的 _misc.prop 漂移。
			current := st.Prop[propID]
			if value, ok := props[propID]; ok {
				if parsed, ok := toInt64(value); ok {
					current = parsed
				}
			}
			next := current + count
			if next < 0 {
				next = 0
			}
			if next > 0 {
				props[propID] = next
			} else {
				delete(props, propID)
			}
			st.Prop[propID] = next
			return map[string]any{"prop": propID, "count": next}, nil
		})
	})
}

// handleSetAuctionTime 实现 POST /api/v5/set_auction_time (调试入口)。
func (m *Module) handleSetAuctionTime(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		at := c.integer("time", 0)
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Auction["time"] = at
			return map[string]any{"time": at}, nil
		})
	})
}

// handleFindRoommate 实现 POST /api/v5/find_roommate。
func (m *Module) handleFindRoommate(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		roommate := c.text("roommate_id", "")
		if roommate == "" {
			return nil, fail("参数有误")
		}
		room := c.text("room_id", "")
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Roommate = append(st.Roommate, roommateState{
				RoommateID: roommate, RoomID: room, At: m.unix(),
			})
			return map[string]any{"roommate_id": roommate, "room_id": room}, nil
		})
	})
}

// handleVisitorShop 实现 GET /api/v5/is_visitor_shop_open。
func (m *Module) handleVisitorShop(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(_ *call) (any, error) {
		return map[string]any{
			"is_open": 1, "state": 1, "status": 1, "visit_task": 1, "open": 1,
		}, nil
	})
}

// handleRespectTeacher 实现 GET /api/v5/respect_teacher。
// 对应 activity/dailyTask.lua 的 qingan (每日首次师门请安, 10 点)。
func (m *Module) handleRespectTeacher(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Respect["times"]++
			st.Respect["point"] += 10
			return map[string]any{
				"times": st.Respect["times"],
				"point": 10,
				"total": st.Respect["point"],
			}, nil
		})
	})
}

// handleRollBackExchange 实现私服遗留 POST /api/v5/roll_back_exchange。
// 回调只看 errcode; 退钱归 buyGoods/shop_exchange_goods, 本模块只记回滚标记。
func (m *Module) handleRollBackExchange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		transID := c.text("client_trans_id", "")
		if transID == "" {
			transID = c.request.PathValue("client_trans_id")
		}
		if transID == "" {
			return nil, fail("缺少流水号")
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Rollback[transID] = rollbackState{State: "failed", At: m.unix()}
			return map[string]any{"state": "failed", "client_trans_id": transID}, nil
		})
	})
}

// handleCheckFailedSign 实现 POST /api/v5/check_failed_normal_sign。
// 官方要求 trans_id (缺失 errcode 3) 且补领记录存在 (否则 errcode 2)。
// Go 侧签到账不在本包, 这里记录校验请求并回 0, 与 Python 一致 (见 doc.go)。
func (m *Module) handleCheckFailedSign(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		transID := c.text("trans_id", "")
		if transID == "" {
			return nil, newFail(3, "invalid action")
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.SignCheck[transID] = m.unix()
			return map[string]any{"trans_id": transID, "state": 0}, nil
		})
	})
}

// handleChallengeLeave 实现 POST /api/v5/challengemap_leave。
func (m *Module) handleChallengeLeave(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		leaveType := c.integer("type", 0)
		if leaveType != 1 && leaveType != 2 && leaveType != 3 {
			return nil, fail("参数出错")
		}
		return m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			// type 1/2 是主动/失败退出：同时结束挑战副本的进行中状态。
			// type 3 是重连，保留 CurrentMap/Attempt/Pending 供 reenter 使用。
			if leaveType != 3 {
				if err := challengemap.ClearActiveState(role); err != nil {
					return nil, err
				}
			}
			st.Challenge = append(st.Challenge, challengeLeaveState{Type: leaveType, At: m.unix()})
			return map[string]any{"type": leaveType, "state": 0}, nil
		})
	})
}

// handleTransferHomegate 实现 POST /api/v5/transfer_homegate_group。
// 客户端 DepartFromFamily 读 data.transferSign (truthy 才写本地标记)。
func (m *Module) handleTransferHomegate(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		familyID := c.text("familyId", "")
		newFamilyID := c.text("newFamilyId", "")
		if familyID == "" || newFamilyID == "" || familyID == "youxia" || familyID == "seclusion" {
			return nil, fail("参数异常")
		}
		sign := m.unix()
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Transfer[familyID] = transferState{New: newFamilyID, Sign: sign}
			return map[string]any{
				"transferSign": sign,
				"familyId":     familyID,
				"newFamilyId":  newFamilyID,
			}, nil
		})
	})
}

// handleAllQixiDelete 实现 GET /api/v5/all_qixi_delete。
func (m *Module) handleAllQixiDelete(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Qixi["deleted"]++
			st.Qixi["t"] = m.unix()
			return map[string]any{"deleted": st.Qixi["deleted"], "state": 0}, nil
		})
	})
}

// handleResetAnniversary 实现 GET /api/v5/reset_anniversary_reward_list。
// anniversary 模块的领取账在它自己的角色字段里, 本包不越界修改; 这里只清
// 本模块的同名镜像计数并回执 (见 doc.go)。
func (m *Module) handleResetAnniversary(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			cleared := len(st.Anniversary)
			st.Anniversary = map[string]int64{}
			st.Anniversary["reset"] = 1
			return map[string]any{"reset": 1, "cleared": cleared}, nil
		})
	})
}

// handleResetXianshi 实现 POST /api/v5/reset_xianshilibao_points。
func (m *Module) handleResetXianshi(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Xianshi["reset"]++
			st.Xianshi["point"] = 0
			return map[string]any{"point": 0, "reset": st.Xianshi["reset"]}, nil
		})
	})
}

// menpaiNames 来自客户端 others/dragonBoat.lua 的门派列表快照。
var menpaiNames = []string{
	"官府", "五毒教", "铁掌帮", "日月神教", "雪山寺", "星宿派", "白驼山", "燕氏皇族",
	"明教", "唐门", "桃花岛", "少林派", "古墓派", "崆峒派", "海鲸帮", "幽冥教",
	"天山派", "江湖浪人", "落月山庄", "金钱帮", "全真教", "天龙寺", "丐帮", "峨眉派",
	"武当派", "华山派", "昆仑派",
}

// handleAllMenpaiTop 实现 GET /api/v5/all_menpai_top。
// 官方来自门派积分榜; 单机用龙舟上传累计的门派积分作为分数来源。
func (m *Module) handleAllMenpaiTop(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(_ *roledata.Role, st *state) (any, error) {
			rows := make([]map[string]any, 0, len(menpaiNames))
			for i, name := range menpaiNames {
				score := st.MenpaiScore[name]
				if score == 0 {
					score = st.Boat.Score[name]
				}
				rows = append(rows, map[string]any{
					"id": strconv.Itoa(i + 1), "menpai": name, "name": name,
					"familytype": 0, "camp": 0, "typeName": "",
					"score": score, "grade": i + 1,
				})
			}
			sort.SliceStable(rows, func(i, j int) bool {
				left, _ := toInt64(rows[i]["score"])
				right, _ := toInt64(rows[j]["score"])
				if left == right {
					return rows[i]["name"].(string) < rows[j]["name"].(string)
				}
				return left > right
			})
			list := make([]any, 0, len(rows))
			for i, row := range rows {
				row["sort"] = i + 1
				list = append(list, row)
			}
			top := list
			if len(top) > 10 {
				top = top[:10]
			}
			return map[string]any{
				"list":        list,
				"menpai_list": list,
				"top":         top,
				"family_list": list,
			}, nil
		})
	})
}

// guideUnlockIDs 是分级引导 (江湖笔录) 依赖的成就解锁点 id, 与 Python 兜底一致。
var guideUnlockIDs = []int64{5000, 5003, 5005, 5006, 5009, 5010, 5011, 5012, 5014}

// handleUnlockRecord 实现 POST /api/v5/update_unlock_record。
// 客户端以数字 jid 为键, 因此应答里的 jid 必须保持数字类型。
func (m *Module) handleUnlockRecord(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		events, _ := c.params["events"].([]any)
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			added := 0
			for _, entry := range events {
				object, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				raw, exists := object["jid"]
				if !exists {
					raw = object["id"]
				}
				jid, ok := normalizeJID(raw)
				if !ok {
					continue
				}
				values, _ := toInt64(object["values"])
				if values == 0 {
					values, _ = toInt64(object["value"])
				}
				expired, _ := toInt64(object["expired_time"])
				st.Unlock[strconv.FormatInt(jid, 10)] = unlockRecord{
					JID: jid, ExpiredTime: expired, Values: values,
				}
				added++
			}
			seeded := 0
			for _, jid := range guideUnlockIDs {
				key := strconv.FormatInt(jid, 10)
				if _, exists := st.Unlock[key]; !exists {
					st.Unlock[key] = unlockRecord{JID: jid, Values: 1}
					seeded++
				}
			}
			rows := make([]any, 0, len(st.Unlock))
			for _, record := range st.Unlock {
				jid, ok := normalizeJID(record.JID)
				if !ok {
					continue
				}
				rows = append(rows, map[string]any{
					"jid": jid, "expired_time": record.ExpiredTime, "values": record.Values,
				})
			}
			return map[string]any{
				"recordList":  rows,
				"record_list": rows,
				"add":         added,
				"seeded":      seeded,
			}, nil
		})
	})
}

func normalizeJID(value any) (int64, bool) {
	switch typed := value.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		return int64(parsed), true
	default:
		return toInt64(value)
	}
}

// handleEventRecord 实现 GET /api/v5/submit_event_record。
func (m *Module) handleEventRecord(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		var snapshot string
		if c.raw != nil {
			if raw, err := json.Marshal(c.raw); err == nil {
				snapshot = string(raw)
			}
		}
		if len(snapshot) > 400 {
			snapshot = snapshot[:400]
		}
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Event = append(st.Event, snapshot)
			return map[string]any{"state": 0, "count": len(st.Event)}, nil
		})
	})
}

// handleIncidentLog 实现 POST /api/v5/add_incident_log。
func (m *Module) handleIncidentLog(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		eventType := c.text("event_type", "")
		param := c.params["envet_param"]
		_, hasUserAttr := c.params["user_attr"]
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Incident = append(st.Incident, incidentState{
				EventType: eventType, Param: param, HasUserAttr: hasUserAttr, At: m.unix(),
			})
			return map[string]any{"state": 0, "count": len(st.Incident)}, nil
		})
	})
}

// handleMultiRecord 实现 POST /api/v5/count_multi_record。
// 上行正文可能直接是答题数组; errcode 非 0 会让客户端问卷卡住。
func (m *Module) handleMultiRecord(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		answers := 0
		switch typed := c.raw.(type) {
		case []any:
			answers = len(typed)
		case map[string]any:
			if list, ok := typed["answers"].([]any); ok {
				answers = len(list)
			}
		}
		today := m.day()
		return m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			st.Multi[today]++
			st.MultiLastAnswers = int64(answers)
			return map[string]any{
				"state":   0,
				"count":   st.Multi[today],
				"answers": answers,
			}, nil
		})
	})
}
