package account

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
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
	hometch := map[string]any{}
	if homeOpened {
		hometch["switchs"] = int64(1)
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

	return map[string]any{
		"account": map[string]any{
			// The official default is an empty map when no volume goods are
			// owned. A numeric 0 or nil makes the client index a non-table.
			"guanqialimit": map[string]any{},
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
			"inheritCount":                int64(0),
			"originalCreateTime":          created.Unix(),
			"privilege_expired_time":      viewingExpiry,
			"privilege_remaining_watches": viewingRemaining,
		},
		"isChangeName":          isChangeName,
		"jiayuantch":            homeOpened,
		"hometch":               hometch,
		"idauth":                idauth,
		"logVersion":            loginVersion(now, roleMeta.UserID),
		"is_cheat":              int64(0),
		"notice":                false,
		"task":                  []any{},
		"selfCreateSkill":       []any{},
		"redDot":                map[string]any{"email": int64(0)},
		"meridianTalentPage":    meridianTalentPage(role),
		"challengeMapCompleted": challengeMapCompleted(role),
	}
}

func loginVersion(now time.Time, userID int64) string {
	sum := md5.Sum([]byte(fmt.Sprintf("%d%d", now.Unix(), userID)))
	return hex.EncodeToString(sum[:])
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

// challengeMapCompleted keeps the official array shape. Empty is valid; a
// numeric zero makes ChallengeMapSystem:initCompletedMapIds fail.
func challengeMapCompleted(role map[string]any) []any {
	completed, ok := role["challengeMapCompleted"].([]any)
	if !ok || completed == nil {
		return []any{}
	}
	return completed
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
