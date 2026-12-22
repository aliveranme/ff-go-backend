package social

import (
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 两条 GroupController 测试路由 (官方仅测试环境使用):
//   - test_add_member: 从同门派成员中找一个加入 tid/gid 团体
//   - test_del_member: 把指定 userid 移出团体
//
// 官方状态在 tbl_group_member + Redis; 本服等价状态在角色档
// `_social.groups["tid|gid"]`。生产环境只对 uuid 含 fzjhtest 的账号开放。

func (m *Module) groupTestAllowed(r *http.Request) bool {
	return !m.production || strings.Contains(r.Header.Get("uuid"), "fzjhtest")
}

func (m *Module) handleTestAddMember(w http.ResponseWriter, r *http.Request) {
	if !m.groupTestAllowed(r) {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) {
		tid, _ := c.params["tid"].(string)
		tid = strings.TrimSpace(tid)
		menpai, _ := c.params["menpai"].(string)
		menpai = strings.TrimSpace(menpai)
		gid, gidOK := toInt64(c.params["gid"])
		if tid == "" || menpai == "" || !gidOK || gid < 1 {
			return nil, fail("参数错误！")
		}
		if menpai == "youxia" {
			return nil, fail("你当前还没有拜入任何一个门派！")
		}
		key := groupKey(tid, gid)
		var result any
		err := m.service.mutateSocial(c.request.Context(), c.account, c.userID, func(_ *roledata.Role, st *socialState) error {
			members := st.Groups[key]
			already := make(map[int64]struct{}, len(members))
			for _, member := range members {
				already[member.UserID] = struct{}{}
			}
			var candidate *groupMember
			for i := range st.Group {
				if st.Group[i].NPC {
					continue
				}
				if _, ok := already[st.Group[i].UserID]; ok {
					continue
				}
				candidate = &st.Group[i]
				break
			}
			if candidate == nil {
				return fail("当前数据库中没有与你相同的门派的成员！")
			}
			st.Groups[key] = append(members, *candidate)
			result = map[string]any{"msg": "添加成员成功！", "userid": candidate.UserID}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	})
}

func (m *Module) handleTestDelMember(w http.ResponseWriter, r *http.Request) {
	if !m.groupTestAllowed(r) {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) {
		userID, userOK := toInt64(c.params["userid"])
		tid, _ := c.params["tid"].(string)
		tid = strings.TrimSpace(tid)
		gid, gidOK := toInt64(c.params["gid"])
		if !userOK || userID <= 0 || tid == "" || !gidOK || gid < 1 {
			return nil, fail("参数错误！")
		}
		key := groupKey(tid, gid)
		var result any
		err := m.service.mutateSocial(c.request.Context(), c.account, c.userID, func(_ *roledata.Role, st *socialState) error {
			members := st.Groups[key]
			for i, member := range members {
				if member.UserID != userID {
					continue
				}
				st.Groups[key] = append(members[:i], members[i+1:]...)
				result = map[string]any{"msg": "删除团体成员成功！"}
				return nil
			}
			return fail("删除团体成员失败！")
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	})
}

func groupKey(tid string, gid int64) string {
	return tid + "|" + strconvFormat(gid)
}

func strconvFormat(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
