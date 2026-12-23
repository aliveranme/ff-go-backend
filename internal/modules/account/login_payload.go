package account

import (
	"crypto/md5"
	"encoding/hex"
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
			"yueka":                       roleInt(role, "yueka"),
			"yueka_reward":                int64(0),
			"yashi":                       roleInt(role, "yashi"),
			"yashiWelfarePoint":           roleInt(role, "yashiWelfarePoint"),
			"baoyuefengshenfu":            roleInt(role, "baoyuefengshenfu"),
			"inheritCount":                int64(0),
			"originalCreateTime":          created.Unix(),
			"privilege_expired_time":      int64(0),
			"privilege_remaining_watches": int64(0),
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
