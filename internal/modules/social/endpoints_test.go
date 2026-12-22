package social

import (
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// TestEndpointsMatchOfficialRoutes 校验每条注册模式都能在官方路由表里找到
// 同方法、同路径的登记 (防止把 /api/v5 路径或 GET/POST 写错)。
func TestEndpointsMatchOfficialRoutes(t *testing.T) {
	env := newTestEnv(t, nil)
	patterns := env.module.OfficialPatterns()
	if len(patterns) != 32 {
		t.Fatalf("registered patterns = %d, want 32 (%v)", len(patterns), patterns)
	}

	for _, pattern := range patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("pattern %q is not \"METHOD /path\"", pattern)
		}
		found := false
		for _, route := range officialapi.Routes {
			if route.Method != method {
				continue
			}
			for _, candidate := range route.Patterns {
				if candidate == path {
					found = true
					break
				}
			}
		}
		if !found {
			t.Errorf("%s is not an official route", pattern)
		}
	}
}

// TestEveryEndpointResponds 是对全部 29 条路由的冒烟: 只要求"不是 404/解密失败",
// 业务错误 (缺参数/缺资源) 也算路由已接管。
func TestEveryEndpointResponds(t *testing.T) {
	env := newTestEnv(t, nil)
	// 先让师门档落一次启动资源, 否则大部分按钮会以资源不足收场 (仍是已接管)。
	teacherInfo(t, env)

	calls := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{"POST", "/api/v5/check_has_gift", nil},
		{"POST", "/api/v5/get_gift", nil},
		{"POST", "/api/v5/send_gift", map[string]any{"to_uid": "43", "gift": "smfriend01"}},
		{"POST", "/api/v5/get_user_intimacy", map[string]any{"to_uid": "43"}},
		{"POST", "/api/v5/update_user_intimacy", map[string]any{"to_uid": "43", "intimacy": 10}},
		{"POST", "/api/v5/add_user_prestige", map[string]any{"addPrestige": 10}},
		{"POST", "/api/v5/get_user_prestige", nil},
		{"GET", "/api/v5/get_group_rank", nil},
		{"POST", "/api/v5/get_user_group", nil},
		{"GET", "/api/v5/get_all_intimacy", nil},
		{"GET", "/api/v5/get_wish_list/1", nil},
		{"POST", "/api/v5/upload_wish_data", map[string]any{"wish_id": "qixiqifu2"}},
		{"POST", "/api/v5/record_wished_data", map[string]any{"record_id": 1, "wish_userid": "42"}},
		{"POST", "/api/v5/add_qixi_record", map[string]any{"uploadStr": "1;a;b;2;key"}},
		{"GET", "/api/v5/get_qixi_record", nil},
		{"POST", "/api/v5/realname_send", map[string]any{"phone": "13800138000"}},
		{"POST", "/api/v5/realname_auth", map[string]any{
			"username": "张三", "idcard": "110101199001011234",
			"phone": "13800138000", "code": "123456",
		}},
		{"POST", "/api/v5/get_teacherBuild_info", nil},
		{"POST", "/api/v5/get_teacherBuild_list", nil},
		{"POST", "/api/v5/get_teacherBuild_tasks", nil},
		{"POST", "/api/v5/get_teacherBuild_donateInfo", map[string]any{"buildTypeId": "100"}},
		{"POST", "/api/v5/build_teacherBuild", map[string]any{"buildTypeId": "101"}},
		{"POST", "/api/v5/donate_teacherBuild", map[string]any{"buildTypeId": "101", "donateId": "10000"}},
		{"POST", "/api/v5/upgrade_teacherBuild", map[string]any{"buildTypeId": "101"}},
		{"POST", "/api/v5/start_teacherBuild_task", map[string]any{"taskId": "100001"}},
		{"POST", "/api/v5/finish_teacherBuild_task", nil},
		{"POST", "/api/v5/speedUp_teacherBuild_task", map[string]any{"cost": 1}},
		{"POST", "/api/v5/stop_teacherBuild_task", nil},
		{"POST", "/api/v5/updata_teacherBuild_flag", map[string]any{"addFlags": []any{"sign100"}}},
	}
	if len(calls) != 29 {
		t.Fatalf("smoke calls = %d, want 29", len(calls))
	}

	for _, item := range calls {
		t.Run(item.path, func(t *testing.T) {
			response := env.call(t, item.method, item.path, item.body)
			if _, ok := response["errcode"]; !ok {
				t.Fatalf("%s %s did not answer with an official envelope: %v",
					item.method, item.path, response)
			}
		})
	}
}
