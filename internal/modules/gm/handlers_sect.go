package gm

import (
	"fmt"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// sectWalletTypes 是官方 test_sect_build_action 的 type → 钱包币种映射。
var sectWalletTypes = map[int64]string{
	1:  "reputation", // 个人功绩
	4:  "sgbpoint",   // 贡献昌盛度
	5:  "gbpoint",    // 师门昌盛度
	7:  "bmaterials1",
	8:  "bmaterials2",
	9:  "bmaterials3",
	10: "bmaterials4",
	11: "bmaterials5",
	12: "bmaterials6",
	13: "renown",
	15: "donate",
	18: "gongxiandian",
	19: "prestige",
}

// handleUpdateUserFamily 实现 SectBuildController::testUpdateUserFamily:
// {familyId, level?} → 角色档 family.name/level。
func (m *Module) handleUpdateUserFamily(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	familyID := stringParam(body, "familyId", "family")
	if familyID == "" {
		m.fail(w, r, 1, "缺少 familyId")
		return
	}
	level, levelPresent, err := intParam(body, "level")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		family, ok := role.Doc["family"].(map[string]any)
		if !ok || family == nil {
			family = map[string]any{}
			role.Doc["family"] = family
		}
		family["name"] = familyID
		if levelPresent {
			family["level"] = level
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"familyId": familyID, "dataVer": m.service.nextDataVer()})
}

// handleRemoveMenpaiTeam 实现 UserController::testRemoveManpaiTeam。
// social 模块当前没有 optedOut 语义, 清空 _social.group 后下一次读取会按门派
// 重新播种默认同门 (doc.go 记录为 gap); GM 仍返回成功并给出真实清空结果。
func (m *Module) handleRemoveMenpaiTeam(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		social, ok := role.Doc[socialKey].(map[string]any)
		if !ok || social == nil {
			social = map[string]any{}
			role.Doc[socialKey] = social
		}
		social["group"] = []any{}
		social["groupFamily"] = ""
		social["optedOut"] = int64(1)
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"cleared": true})
}

// handleSectBuildAction 实现 SectBuildController::testSectBuildAction。
// 17=养真丹(物品), 2/16=师门档字段, 3/6=重置师门日常, 其余钱包币种。
func (m *Module) handleSectBuildAction(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	buildType, present, err := intParam(body, "type")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present {
		m.fail(w, r, 1, "缺少 type")
		return
	}
	number, _, err := intParam(body, "number", "num")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)

	if buildType == 17 {
		var balance int64
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			if number < 0 {
				left, err := role.SpendItem("ygpill", -number)
				if err != nil {
					return err
				}
				balance = left
				return nil
			}
			role.AddItem("ygpill", number)
			balance = role.ItemCount("ygpill")
			return nil
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"ygpill": balance})
		return
	}

	if currency, ok := sectWalletTypes[buildType]; ok {
		action := "add"
		if number < 0 {
			action = "remove"
		}
		balance, err := m.service.changeCurrency(r.Context(), account, userID, currency, action, number)
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		version := m.service.nextDataVer()
		m.ok(w, r, map[string]any{
			"currencyVersion": version,
			"dataVer":         version,
			currency:          balance,
		})
		return
	}

	switch buildType {
	case 2, 16:
		field := "diligent"
		if buildType == 16 {
			field = "featscount"
		}
		var updated int64
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			teacher, err := teacherDocument(role)
			if err != nil {
				return err
			}
			current, _ := toInt64(teacher[field])
			updated = current + number
			if updated < 0 {
				updated = 0
			}
			teacher[field] = updated
			return saveTeacherDocument(role, teacher)
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{field: updated})
		return
	case 3:
		// 重置师门日常任务进度/当前任务。
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			teacher, err := teacherDocument(role)
			if err != nil {
				return err
			}
			teacher["taskNumDay"] = int64(0)
			delete(teacher, "task")
			teacher["day"] = m.service.gameDayDash()
			return saveTeacherDocument(role, teacher)
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"taskNumDay": int64(0)})
		return
	case 6:
		// 立即刷新门派昌盛度: 官方清 Redis pointsort 缓存; 本服昌盛度直接以
		// 钱包 gbpoint 为真源, 没有缓存。返回当前真实余额, 绝不碰师门日常进度。
		balance, err := m.service.balance(r.Context(), account, userID, "gbpoint")
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.log.Info("sect build degree refresh", "account", account, "user", userID, "gbpoint", balance)
		m.ok(w, r, map[string]any{"gbpoint": balance, "refreshed": true})
		return
	case 14:
		// 服务端没有每日捐献计数 (官方同一语义: 不扣任何账)。
		m.ok(w, r, nil)
		return
	default:
		m.fail(w, r, 1, fmt.Sprintf("本服没有该师门建设类型的账：%d", buildType))
		return
	}
}

// teacherDocument 读取师门建设档。social 模块把 _teacherBuild 存成对象
// (storeState 写 role.Doc[key] = map), 而 Python 版是 JSON 字符串; 两种都接受,
// 写回统一用对象, 保证 social 的 teacherOf 能解到同一份数据。
func teacherDocument(role *roledata.Role) (map[string]any, error) {
	if existing, ok := role.Doc[teacherBuildKey].(map[string]any); ok && existing != nil {
		return existing, nil
	}
	return stateDocument(role, teacherBuildKey)
}

func saveTeacherDocument(role *roledata.Role, teacher map[string]any) error {
	role.Doc[teacherBuildKey] = teacher
	return nil
}

// handleResetSectGuidance 实现 SectBuildController::testResetSectGuidance:
// 把每周师门指点次数恢复到 2 次, 周键与 meridian 模块一致。
func (m *Module) handleResetSectGuidance(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, meridianKey)
		if err != nil {
			return err
		}
		state["guidanceCount"] = int64(2)
		state["guidanceWeek"] = gameWeek(m.service.nowTime())
		return storeStateDocument(role, meridianKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"guidanceCount": int64(2)})
}

func gameWeek(now time.Time) string {
	shifted := now.In(time.Local).Add(-5 * time.Hour)
	year, week := shifted.ISOWeek()
	return fmt.Sprintf("%04d%02d", year, week)
}

// handleUpdateBuildingDegree 实现 SectBuildController::testUpdateBuildingDegree:
// {buildTypeId, number} → _teacherBuild.builds[buildTypeId].exp。
func (m *Module) handleUpdateBuildingDegree(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	buildID := stringParam(body, "buildTypeId", "buildId")
	if buildID == "" {
		m.fail(w, r, 1, "缺少 buildTypeId")
		return
	}
	number, present, err := intParam(body, "number", "num")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present {
		m.fail(w, r, 1, "缺少 number")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var exp, lv int64
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		teacher, err := teacherDocument(role)
		if err != nil {
			return err
		}
		builds, ok := teacher["builds"].(map[string]any)
		if !ok || builds == nil {
			builds = map[string]any{}
			teacher["builds"] = builds
		}
		build, ok := builds[buildID].(map[string]any)
		if !ok || build == nil {
			build = map[string]any{}
			builds[buildID] = build
		}
		current, _ := toInt64(build["exp"])
		exp = current + number
		if exp < 0 {
			exp = 0
		}
		build["exp"] = exp
		lv, _ = toInt64(build["lv"])
		return saveTeacherDocument(role, teacher)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"buildTypeId":     buildID,
		"buildTeacherExp": exp,
		"exp":             exp,
		"buildLv":         lv,
		"calcLv":          lv,
	})
}

// handleUpdateYashi 实现 HangUpTaskController::testUpdateYashi:
// 写雅士到期时间; shop 模块读 _shop.privilege.yashi_expired_time。
func (m *Module) handleUpdateYashi(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	data, ok := objectParam(body, "data")
	if !ok {
		m.fail(w, r, 1, "参数错误")
		return
	}
	expired, hasExpired, err := intParam(data, "expired_time")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	created, hasCreated, err := intParam(data, "create_time")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		shop := documentMap(role, shopKey)
		privilege := mapField(shop, "privilege")
		if hasExpired {
			privilege["yashi_expired_time"] = expired
		}
		if hasCreated {
			privilege["yashi_create_time"] = created
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"expired_time": expired})
}

// anecdoteMax 与 Python challenge_map.ANECDOTES_MAX 一致。
const anecdoteMax int64 = 90

// handleRevertAnecdote 实现 ChallengeDungeonController::revertAnecdote。
func (m *Module) handleRevertAnecdote(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		anecdote, ok := role.Doc[anecdoteKey].(map[string]any)
		if !ok || anecdote == nil {
			anecdote = map[string]any{}
			role.Doc[anecdoteKey] = anecdote
		}
		anecdote["number"] = anecdoteMax
		anecdote["max_number"] = anecdoteMax
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"number": anecdoteMax, "max_number": anecdoteMax})
}
