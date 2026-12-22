package social

import (
	"context"
	"fmt"
)

// CPTaskData 实现官方 get_cp_task_data: 返回结缘/断缘计数。
// 本服没有 tbl_count 管理库; 只读角色档 _social.cp 的权威计数, 缺省为 0。
func (s *Service) CPTaskData(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	out := map[string]any{"make_cp": int64(0), "break_cp": int64(0)}
	if doc, ok := role.Doc["_social"].(map[string]any); ok {
		if cp, ok := doc["cp"].(map[string]any); ok {
			if v, ok := cp["make_cp"]; ok {
				out["make_cp"] = v
			}
			if v, ok := cp["break_cp"]; ok {
				out["break_cp"] = v
			}
		}
	}
	return out, nil
}
