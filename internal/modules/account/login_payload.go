package account

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

// officialLoginData builds the account/role envelope from UserController::
// getGameUserInfo2. The client dereferences account.guanqialimit and several
// role fields without nil checks, so every field in the official default
// payload must be present with the same JSON type.
//
// Keep this authoritative for both local and cloud deployments: the local
// server is not allowed to return a different "minimal" contract.
func officialLoginData(acc Account, roleMeta Role, role map[string]any, state *accountState, now time.Time, realNameRequired bool) map[string]any {
	created := roleMeta.CreatedAt
	if created.IsZero() {
		created = acc.CreatedAt
	}

	homeOpened := inheritFlag(role, "家园引导") >= 2
	homeSwitchs, hasHomeSwitch := homeSwitchState(role)
	if hasHomeSwitch {
		// _map.home_switch 由 get_home_switch 成功时写入，是比角色标记更
		// 直接的"已开启"证据；同时读取 switchs 反映 query_home_switch 关闭态。
		homeOpened = true
	}
	hometch := map[string]any{}
	if homeOpened {
		if !hasHomeSwitch {
			homeSwitchs = 1
		}
		hometch["switchs"] = homeSwitchs
	}

	// Local/offline defaults to an empty idauth so the client skips the
	// real-name dialog. Cloud can enable the same official gate by config;
	// the state and endpoint contract do not change.
	idauth := map[string]any{}
	if realNameRequired && state != nil && state.RealName != nil {
		idauth["isbind"] = true
		idauth["isadult"] = state.RealName.Adult
	}

	isChangeName := false
	if state != nil {
		isChangeName = state.Profile.NameChangedAt > 0
	}
	nowUnix := now.Unix()
	yuekaExpiry := privilegeExpiry(role, "yueka_expired_time")
	if yuekaExpiry <= nowUnix {
		yuekaExpiry = 0
	}
	yashiExpiry := privilegeExpiry(role, "yashi_expired_time")
	if yashiExpiry <= nowUnix {
		yashiExpiry = 0
	}
	monthCloneExpiry := privilegeExpiry(role, "byfenshenfu_expired_time")
	if monthCloneExpiry <= nowUnix {
		monthCloneExpiry = 0
	}
	viewingExpiry, viewingRemaining := viewingLoginState(role, now)

	data := map[string]any{
		"account": map[string]any{
			// 单机版关卡全解锁：客户端按 volume_1..volume_8 写 m_volume。
			"guanqialimit": guanqialimit(),
			"duocundang":   int64(0),
			"cid":          acc.CID,
			"createTime":   acc.CreatedAt.Unix(),
		},
		"role": map[string]any{
			"yueka":                       yuekaExpiry,
			"yueka_reward":                yuekaRewardFlag(role, now),
			"yashi":                       yashiExpiry,
			"yashiWelfarePoint":           yashiWelfarePoint(role),
			"baoyuefengshenfu":            monthCloneExpiry,
			"inheritCount":                inheritCountOf(role),
			"originalCreateTime":          created.Unix(),
			"privilege_expired_time":      viewingExpiry,
			"privilege_remaining_watches": viewingRemaining,
		},
		"isChangeName":       isChangeName,
		"jiayuantch":         homeOpened,
		"hometch":            hometch,
		"idauth":             idauth,
		"logVersion":         loginVersion(now, roleMeta.UserID),
		"is_cheat":           int64(0),
		"notice":             false,
		"task":               []any{},
		"selfCreateSkill":    []any{},
		"redDot":             map[string]any{"email": int64(0)},
		"meridianTalentPage": meridianTalentPage(role),
		// 客户端直接遍历该数组；无 _challengemap 时必须仍回空数组而不是缺字段。
		"challengeMapCompleted": []any{},
	}
	if completed, ok := challengeMapCompleted(role); ok {
		data["challengeMapCompleted"] = completed
	}
	for key, value := range upgradeLevels(role) {
		data[key] = value
	}
	return data
}

// guanqialimit unlocks all eight story volumes for the offline server, matching
// the single-player rule (client sets m_volume[volume_N] from this map).
func guanqialimit() map[string]any {
	out := make(map[string]any, 8)
	for i := 1; i <= 8; i++ {
		out["volume_"+strconv.Itoa(i)] = int64(1)
	}
	return out
}

// upgradeLevels projects economy upgrade state into the login correction fields
// used by ControllLayer (bag/warehouse capacities and shenbing limits).
func upgradeLevels(role map[string]any) map[string]any {
	out := map[string]any{}
	var state struct {
		BagLevel        int64 `json:"bagLevel"`
		WarehouseLevel  int64 `json:"warehouseLevel"`
		ArsenalLevel    int64 `json:"arsenalLevel"`
		WeaponHoldLevel int64 `json:"weaponholdLevel"`
	}
	if text, ok := role["_economy"].(string); ok && text != "" {
		_ = json.Unmarshal([]byte(text), &state)
	} else if economyState, ok := role["_economy"].(map[string]any); ok {
		state.BagLevel = anyInt(economyState["bagLevel"])
		state.WarehouseLevel = anyInt(economyState["warehouseLevel"])
		state.ArsenalLevel = anyInt(economyState["arsenalLevel"])
		state.WeaponHoldLevel = anyInt(economyState["weaponholdLevel"])
	}
	tables := loadAccountUpgradeTables()

	bagLevel := max(state.BagLevel, exactLevelForSpace(tables["bag"], docInt64(role["weight"])))
	if bagLevel > 0 {
		out["bag_level"] = bagLevel
	}
	warehouseSpace := docInt64(role["baseCkLimit"])
	if warehouseSpace <= 0 {
		warehouseSpace = docInt64(role["ckLimit"])
	}
	warehouseLevel := max(state.WarehouseLevel, exactLevelForSpace(tables["warehouse"], warehouseSpace))
	if warehouseLevel > 0 {
		out["warehouse_level"] = warehouseLevel
	}
	// carry 表的 id 与 bagcount（携带把数）一致，客户端把该值直接写入上限。
	if carryLevel := max(state.ArsenalLevel, docInt64(role["bagShenBingNumLimit"])); carryLevel > 0 {
		if count := spaceForLevel(tables["carry"], carryLevel); count > 0 {
			out["arsenal_level"] = count
		} else {
			out["arsenal_level"] = carryLevel
		}
	}
	holdLevel := max(state.WeaponHoldLevel, nearestLevelForSpace(tables["hold"], docInt64(role["shenBingNumLimit"])))
	if holdLevel > 0 {
		out["weaponhold_level"] = holdLevel
	}
	return out
}

func docInt64(value any) int64 {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := strconv.ParseInt(typed.String(), 10, 64)
		return parsed
	case string:
		parsed, _ := strconv.ParseInt(typed, 10, 64)
		return parsed
	default:
		return anyInt(value)
	}
}

var (
	upgradeTablesOnce sync.Once
	upgradeTables     map[string]map[int64]int64 // kind -> level -> bagcount
)

func loadAccountUpgradeTables() map[string]map[int64]int64 {
	upgradeTablesOnce.Do(func() {
		upgradeTables = map[string]map[int64]int64{}
		files := map[string]string{
			"bag":       "assets/bag_upgrade.json",
			"warehouse": "assets/warehouse_upgrade.json",
			"carry":     "assets/shenbing_carry.json",
			"hold":      "assets/shenbing_hold.json",
		}
		for kind, path := range files {
			raw, err := modules.ModuleFS("economy").ReadFile(path)
			if err != nil {
				continue
			}
			var rows map[string]struct {
				BagCount int64 `json:"bagcount"`
			}
			if json.Unmarshal(raw, &rows) != nil {
				continue
			}
			table := make(map[int64]int64, len(rows))
			for key, row := range rows {
				level, err := strconv.ParseInt(key, 10, 64)
				if err != nil || row.BagCount <= 0 {
					continue
				}
				table[level] = row.BagCount
			}
			upgradeTables[kind] = table
		}
	})
	return upgradeTables
}

func exactLevelForSpace(table map[int64]int64, space int64) int64 {
	if space <= 0 || len(table) == 0 {
		return 0
	}
	var level int64
	for candidate, count := range table {
		if count == space && candidate > level {
			level = candidate
		}
	}
	return level
}

func nearestLevelForSpace(table map[int64]int64, space int64) int64 {
	if space <= 0 || len(table) == 0 {
		return 0
	}
	var (
		level   int64
		best    int64
		bestSet bool
	)
	for candidate, count := range table {
		diff := count - space
		if diff < 0 {
			diff = -diff
		}
		if !bestSet || diff < best || (diff == best && candidate > level) {
			level, best, bestSet = candidate, diff, true
		}
	}
	return level
}

func spaceForLevel(table map[int64]int64, level int64) int64 {
	if len(table) == 0 || level <= 0 {
		return 0
	}
	if count, ok := table[level]; ok {
		return count
	}
	return 0
}

func loginVersion(now time.Time, userID int64) string {
	sum := md5.Sum([]byte(fmt.Sprintf("%d%d", now.Unix(), userID)))
	return hex.EncodeToString(sum[:])
}

// homeSwitchState reads _map.home_switch from the role document. The role
// document stores `_map` as an object, but accept a JSON string for legacy
// saves too. Returns (switchs, present).
func homeSwitchState(role map[string]any) (int64, bool) {
	raw, ok := role["_map"]
	if !ok || raw == nil {
		return 0, false
	}
	var doc map[string]any
	switch typed := raw.(type) {
	case map[string]any:
		doc = typed
	case string:
		decoder := json.NewDecoder(strings.NewReader(typed))
		decoder.UseNumber()
		if decoder.Decode(&doc) != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	if doc == nil {
		return 0, false
	}
	row, ok := doc["home_switch"].(map[string]any)
	if !ok || row == nil {
		return 0, false
	}
	switchs := anyInt(row["switchs"])
	if switchs != 1 && switchs != 2 {
		switchs = 1
	}
	return switchs, true
}

// inheritFlag reads Role._inherit_flags[key] from a client save. Values are
// written as numbers by the game, but accept strings as well.
func inheritFlag(role map[string]any, key string) int64 {
	flags, ok := role["_inherit_flags"].(map[string]any)
	if !ok {
		return 0
	}
	return anyInt(flags[key])
}

func roleInt(role map[string]any, key string) int64 {
	return anyInt(role[key])
}

func anyInt(value any) int64 {
	switch n := value.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		parsed, err := n.Int64()
		if err == nil {
			return parsed
		}
	case string:
		parsed, err := strconv.ParseInt(n, 10, 64)
		if err == nil {
			return parsed
		}
	}
	return 0
}

// meridianTalentPage returns the numeric page count expected by
// MeridianRoleSystemImpl:repairMeridianData. Official JmSkillPage starts at one;
// GM-created pages are contiguous, so the largest numeric key is the count.
func meridianTalentPage(role map[string]any) int64 {
	count := int64(1)
	imprintings, ok := role["m_meridianImprintings"].(map[string]any)
	if !ok {
		return count
	}
	switch pages := imprintings["mPageList"].(type) {
	case map[string]any:
		for raw := range pages {
			page, err := strconv.ParseInt(raw, 10, 64)
			if err == nil && page > count {
				count = page
			}
		}
	case []any:
		if int64(len(pages)) > count {
			count = int64(len(pages))
		}
	}
	return count
}

// challengeMapCompleted derives the completed map ids from the server-owned
// _challengemap state. When the state is absent/unparseable the key is omitted
// so the client's local completions are not cleared by an empty array.
func challengeMapCompleted(role map[string]any) ([]any, bool) {
	text, ok := role["_challengemap"].(string)
	if !ok || text == "" {
		return nil, false
	}
	var state struct {
		Finished map[string]int64 `json:"finished"`
	}
	if err := json.Unmarshal([]byte(text), &state); err != nil {
		return nil, false
	}
	if state.Finished == nil {
		return nil, false
	}
	ids := make([]string, 0, len(state.Finished))
	for id, count := range state.Finished {
		if id != "" && count > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out, true
}

// privilegeExpiry 读角色档 _shop.privilege 里的特权到期时间。
func privilegeExpiry(role map[string]any, key string) int64 {
	shop, _ := role["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	return anyInt(privilege[key])
}

// yashiWelfarePoint 读雅士福利额度 (_miscextra.yashi.point)。
func yashiWelfarePoint(role map[string]any) int64 {
	extra, _ := role["_miscextra"].(map[string]any)
	yashi, _ := extra["yashi"].(map[string]any)
	if point := anyInt(yashi["point"]); point > 0 {
		return point
	}
	return roleInt(role, "yashiWelfarePoint")
}

// viewingLoginState 返回观影堂特权到期时间与当日剩余跳过次数。
func viewingLoginState(role map[string]any, now time.Time) (int64, int64) {
	misc, _ := role["_misc"].(map[string]any)
	viewing, _ := misc["viewing"].(map[string]any)
	expiry := anyInt(viewing["privilegeExpired"])
	if expiry <= now.Unix() {
		return 0, 0
	}
	used := int64(0)
	if day, _ := viewing["day"].(string); day == now.Format("2006-01-02") {
		used = anyInt(viewing["privilegeUsed"])
	}
	remaining := int64(8) - used
	if remaining < 0 {
		remaining = 0
	}
	return expiry, remaining
}

// yuekaRewardFlag 返回当日名士福利是否已领取 (与 shop claimPrivilegeReward 的日切口径一致)。
func yuekaRewardFlag(role map[string]any, now time.Time) int64 {
	shop, _ := role["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	day := now.Add(-5 * time.Hour).Format("20060102")
	if dayText, _ := privilege["daily_day"].(string); dayText == day && anyInt(privilege["daily_claimed"]) != 0 {
		return 1
	}
	return 0
}

// inheritCountOf 读取角色档里的传承次数（唯一权威值，由 inheritskin 写入
// heir 存档）；缺省为 0。主界面/榜单都按该值展示（G2-19）。
func inheritCountOf(role map[string]any) int64 {
	value, ok := role["inheritCount"]
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case float64:
		if typed > 0 {
			return int64(typed)
		}
	case int64:
		if typed > 0 {
			return typed
		}
	case int:
		if typed > 0 {
			return int64(typed)
		}
	case json.Number:
		if parsed, err := typed.Int64(); err == nil && parsed > 0 {
			return parsed
		}
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}
