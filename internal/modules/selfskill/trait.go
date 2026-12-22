package selfskill

import (
	"context"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TestAddZhaoTrait 实现官方测试路由 test_add_zhaoTrait。
//
// 官方按 trait 查固定词缀效果, 合并到招式的 zhao_damage/zhao_survival;
// 本服没有固定的 trait -> 效果表, 因此把 trait 作为词缀 id 追加到
// atkAffixs (攻击特性槽), 并返回与 getInfo 相同的招式对象。查不到书/招式
// 时按官方返回 errcode 1。
func (s *Service) TestAddZhaoTrait(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	skillID := intParam(params, "skillId")
	zhaoIndex := intParam(params, "zhaoIndex")
	trait := intParam(params, "trait")
	if skillID <= 0 || zhaoIndex < 0 || trait <= 0 {
		return nil, failf(1, "参数错误")
	}
	var out map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		for _, book := range st.books() {
			if st.bookID(book) != skillID {
				continue
			}
			zhaos := anyList(book["zhaos"])
			for _, raw := range zhaos {
				zhao, ok := raw.(map[string]any)
				if !ok || intValue(zhao["index"]) != zhaoIndex {
					continue
				}
				affixes := append(anyList(zhao["atkAffixs"]), map[string]any{"id": trait})
				zhao["atkAffixs"] = affixes
				book["zhaos"] = zhaos
				out = zhaoPayload(zhao)
				break
			}
			if out != nil {
				break
			}
		}
		if out == nil {
			return failf(1, "参数错误")
		}
		if err := st.save(role); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: test add zhao trait: %w", err)
	}
	return out, nil
}
