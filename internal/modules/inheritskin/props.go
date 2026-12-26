package inheritskin

import (
	"context"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// PropEntry 是 get_propList 应答的一项 (官方 getSelfPropTList 的 {propId,count})。
type PropEntry struct {
	PropID string
	Count  int64
}

// HasProp reports whether propID exists in the official selfCreatedSkill
// propMap snapshot (used by dailymisc add_prop to validate GM grants).
func (s *Service) HasProp(propID string) bool {
	if s == nil || s.content == nil {
		return false
	}
	_, ok := s.content.Prop(strings.TrimSpace(propID))
	return ok
}

// PropList 实现 get_propList/<propType>:
// 1 = 创作道具, 2 = 改良道具 (官方 SelfcreatedController::getSelfPropLists)。
//
// 道具账复用官方 add_prop 的 _misc.prop (见 state.go), 只回 propMap 里认识的道具。
func (s *Service) PropList(ctx context.Context, accountID string, userID, propType int64) ([]PropEntry, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	props := propsOf(role)
	out := make([]PropEntry, 0, len(props))
	for id, count := range props {
		if count <= 0 {
			continue
		}
		if !s.content.PropMatchesType(id, propType) {
			continue
		}
		out = append(out, PropEntry{PropID: id, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PropID < out[j].PropID })
	return out, nil
}

// Payload 把道具列表转成官方数组应答。
func propEntriesPayload(entries []PropEntry) []map[string]any {
	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		out = append(out, map[string]any{"propId": entry.PropID, "count": entry.Count})
	}
	return out
}

// UseCreateProp 实现 use_create_prop (官方 SelfCreatedwx::setSelfcreativeProp):
// 选定一件创作卷轴, 每次自创只能用一个。
func (s *Service) UseCreateProp(ctx context.Context, accountID string, userID int64, propID string, lv int64) (map[string]any, error) {
	propID = strings.TrimSpace(propID)
	if propID == "" {
		return nil, fail("道具使用不能为空")
	}
	prop, ok := s.content.Prop(propID)
	if !ok {
		return nil, fail("请使用正确的创作道具")
	}
	var left int64
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if propsOf(role)[propID] <= 0 {
			return fail("使用的道具不存在")
		}
		if st.PropActive != "" {
			message := prop.InconformityText
			if message == "" {
				message = "你还有尚未进行自创的卷轴"
			}
			return fail(message)
		}
		if lv < prop.NeedLevel {
			return fail("玩家等级不符合使用道具")
		}
		var consumeErr error
		left, consumeErr = consumeProp(role, propID)
		if consumeErr != nil {
			return consumeErr
		}
		st.PropActive = propID
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"prop":   propID,
		"errmsg": "道具使用成功",
		"count":  left,
	}, nil
}

// UseImproveProp 实现 use_improve_prop (官方 SelfCreatedwx::setSelfImproveProp):
// 对正在创作的招式消耗一件改良书卷。
//
// 官方按 tbl_selfcreate_content.zhao_quality 校验 needZhaoQuality; 本后端没有
// 自创武学的服务端状态, 因此只校验「正在创作」(已用创作卷轴) + 等级 + 持有量,
// 招式品质/模板重掷由客户端自己的书籍数据决定 (doc.go 记差异)。
func (s *Service) UseImproveProp(ctx context.Context, accountID string, userID int64, propID, skillID string, zhaoIndex, lv int64) (map[string]any, error) {
	propID = strings.TrimSpace(propID)
	skillID = strings.TrimSpace(skillID)
	if propID == "" || skillID == "" || zhaoIndex <= 0 || lv <= 0 {
		return nil, fail("参数错误")
	}
	prop, ok := s.content.Prop(propID)
	if !ok {
		return nil, fail("请使用正确的创作道具")
	}
	var left int64
	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if st.PropActive == "" {
			return fail("改良招式当前只适用于正在创作的武学")
		}
		if propsOf(role)[propID] <= 0 {
			return fail("使用的道具不存在")
		}
		if lv < prop.NeedLevel {
			return fail("需求角色等级未达标")
		}
		var consumeErr error
		left, consumeErr = consumeProp(role, propID)
		if consumeErr != nil {
			return consumeErr
		}
		st.Improvements = append(st.Improvements, improvement{
			SkillID:   skillID,
			ZhaoIndex: zhaoIndex,
			PropID:    propID,
			Level:     lv,
			At:        s.unix(),
		})
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"prop":      propID,
		"name":      prop.Name,
		"skillId":   skillID,
		"zhaoIndex": zhaoIndex,
		"count":     left,
	}, nil
}
