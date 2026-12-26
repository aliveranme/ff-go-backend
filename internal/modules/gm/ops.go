package gm

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	modules "aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/modules/meridian"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 客户端 client_ink GM 面板已上线、但不在官方 PHP 路由表的扩展端点：
// gm_xinshen_max / gm_shenbing_limit / gm_shenbing_weight。所有数值来自
// 官方内嵌内容 (fist progression.json) 或角色档/入参，不猜测。

var (
	fistProgressOnce sync.Once
	fistProgressErr  error
	fistBaseXinShen  int64
	fistMaxStage     int64
	fistMaxMind      int64
)

func loadFistXinShenTop() error {
	fistProgressOnce.Do(func() {
		fs := modules.ModuleFS("fist")
		rawParams, err := fs.ReadFile("assets/params.json")
		if err != nil {
			fistProgressErr = fmt.Errorf("gm: reading fist params: %w", err)
			return
		}
		var params struct {
			BaseXinShenMax int64 `json:"baseXinShenMax"`
		}
		if err := json.Unmarshal(rawParams, &params); err != nil {
			fistProgressErr = fmt.Errorf("gm: decoding fist params: %w", err)
			return
		}
		rawProgress, err := fs.ReadFile("assets/progression.json")
		if err != nil {
			fistProgressErr = fmt.Errorf("gm: reading fist progression: %w", err)
			return
		}
		var progress struct {
			MindUpgrades []struct {
				Stage   int64 `json:"stage"`
				MaxMind int64 `json:"maxMind"`
			} `json:"mindUpgrades"`
		}
		if err := json.Unmarshal(rawProgress, &progress); err != nil {
			fistProgressErr = fmt.Errorf("gm: decoding fist progression: %w", err)
			return
		}
		if params.BaseXinShenMax <= 0 || len(progress.MindUpgrades) == 0 {
			fistProgressErr = fmt.Errorf("gm: fist xinshen content incomplete")
			return
		}
		fistBaseXinShen = params.BaseXinShenMax
		for _, row := range progress.MindUpgrades {
			if row.Stage > fistMaxStage {
				fistMaxStage = row.Stage
				fistMaxMind = row.MaxMind
			}
		}
	})
	return fistProgressErr
}

// handleGMXinShenMax 实现 gm_xinshen_max: 按官方 maxMindUpgrade 表逐级升到顶，
// 跳过精力门槛但逐级推进，返回客户端需要的 level/max。
func (m *Module) handleGMXinShenMax(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	if err := loadFistXinShenTop(); err != nil {
		m.fail(w, r, 1, err.Error())
		return
	}
	if fistMaxStage < 2 {
		m.fail(w, r, 1, "心神升级配置异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	targetLevel := fistMaxStage - 1
	maximum := fistBaseXinShen + fistMaxMind
	var startedAt int64
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, fistKey)
		if err != nil {
			return err
		}
		startedAt, _ = toInt64(state["xsLevel"])
		state["xsInit"] = true
		state["xsLevel"] = targetLevel
		state["xsCurr"] = maximum
		state["xsRecoverStart"] = int64(0)
		state["xsLast"] = m.service.now()
		return storeStateDocument(role, fistKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"level":  targetLevel + 1,
		"max":    maximum,
		"stages": targetLevel - startedAt,
	})
}

// handleGMShenbingLimit 实现 gm_shenbing_limit: 写角色档携带/拥有上限
// (bagShenBingNumLimit / shenBingNumLimit, 1..500)。不复用 warehouseLevel。
func (m *Module) handleGMShenbingLimit(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	limit, present, err := intParam(body, "limit")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present {
		limit = 500
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var old int64
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		old = role.Int("bagShenBingNumLimit")
		role.SetInt("bagShenBingNumLimit", limit)
		role.SetInt("shenBingNumLimit", limit)
		flags := documentMap(role, "_flags")
		flags["GM_神兵上限"] = limit
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"limit": limit, "old": old})
}

// handleGMShenbingWeight 实现 gm_shenbing_weight: {weight, id?} 批量/单把写
// 神兵重量 (0..100000，允许小数)，并打 gmWeight 标记。
func (m *Module) handleGMShenbingWeight(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	weight, present, err := floatParam(body, "weight")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present || math.IsNaN(weight) || math.IsInf(weight, 0) {
		m.fail(w, r, 1, "重量必须是有限数字")
		return
	}
	if weight < 0 {
		weight = 0
	}
	if weight > 100000 {
		weight = 100000
	}
	weaponID := stringParam(body, "id", "wid")
	account := officialAccount(r)
	userID := officialUser(r)
	var changed []string
	var weapons []map[string]any
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		weapons = roleWeaponsDoc(role)
		if len(weapons) == 0 {
			return fmt.Errorf("%w: 还没有神兵", errBadRequest)
		}
		for _, weapon := range weapons {
			if weapon == nil {
				continue
			}
			if weaponID != "" && stringParam(weapon, "id", "wid") != weaponID {
				continue
			}
			if weight == math.Trunc(weight) {
				weapon["weight"] = int64(weight)
			} else {
				weapon["weight"] = weight
			}
			weapon["gmWeight"] = 1
			changed = append(changed, stringParam(weapon, "id", "wid"))
		}
		if len(changed) == 0 {
			return fmt.Errorf("%w: 找不到神兵 %s", errBadRequest, weaponID)
		}
		storeRoleWeaponsDoc(role, weapons)
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	items := make([]any, len(weapons))
	for i, weapon := range weapons {
		items[i] = weapon
	}
	outWeight := any(int64(weight))
	if weight != math.Trunc(weight) {
		outWeight = weight
	}
	m.ok(w, r, map[string]any{
		"shenBingItems": items,
		"weight":        outWeight,
		"changed":       len(changed),
		"ids":           changed,
	})
}

func floatParam(body map[string]any, key string) (float64, bool, error) {
	raw, ok := body[key]
	if !ok {
		return 0, false, nil
	}
	switch typed := raw.(type) {
	case json.Number:
		value, err := typed.Float64()
		if err != nil {
			return 0, true, fmt.Errorf("%w: %s is not a number", errBadRequest, key)
		}
		return value, true, nil
	case float64:
		return typed, true, nil
	case float32:
		return float64(typed), true, nil
	case int:
		return float64(typed), true, nil
	case int64:
		return float64(typed), true, nil
	case string:
		value, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, true, fmt.Errorf("%w: %s is not a number", errBadRequest, key)
		}
		return value, true, nil
	default:
		return 0, true, fmt.Errorf("%w: %s is not a number", errBadRequest, key)
	}
}

func roleWeaponsDoc(role *roledata.Role) []map[string]any {
	raw, ok := role.Doc["shenBingItems"]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, entry := range typed {
			if weapon, ok := entry.(map[string]any); ok && weapon != nil {
				out = append(out, weapon)
			}
		}
		return out
	case []map[string]any:
		return typed
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]map[string]any, 0, len(keys))
		for _, key := range keys {
			if weapon, ok := typed[key].(map[string]any); ok && weapon != nil {
				out = append(out, weapon)
			}
		}
		return out
	}
	return nil
}

func storeRoleWeaponsDoc(role *roledata.Role, weapons []map[string]any) {
	items := make([]any, len(weapons))
	for i, weapon := range weapons {
		items[i] = weapon
	}
	role.Doc["shenBingItems"] = items
}

// handleGMMeridianAll 实现 gm_meridian_all: 调 meridian 域内操作全开隐脉，
// 不直接改别的模块状态。
func (m *Module) handleGMMeridianAll(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var info map[string]any
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		data, err := meridian.ActivateAllHidden(role, m.service.nowTime())
		if err != nil {
			return err
		}
		info = data
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, info)
}
