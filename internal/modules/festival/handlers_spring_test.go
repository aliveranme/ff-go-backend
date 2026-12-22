package festival

import (
	"encoding/json"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func dataArray(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	rows, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response = %v)", response["data"], response)
	}
	return rows
}

func TestSpringFestivalListAndStatus(t *testing.T) {
	env := newTestEnv(t, nil)
	env.now = time.Date(2026, 10, 24, 12, 0, 0, 0, time.Local)

	rows := dataArray(t, env.call(t, "GET", "/api/v5/get_spring_festival_list", nil))
	if len(rows) != 19 {
		t.Fatalf("activity list length = %d, want 19", len(rows))
	}
	first := dataMap(t, rows[0])
	if got, _ := first["activity_id"].(string); got != "weekslcd" {
		t.Fatalf("nearest-expiring activity = %v, want weekslcd (sorted by end)", first["activity_id"])
	}
	if got, _ := first["time"].(string); got == "" || got == "永久" {
		t.Fatalf("countdown text = %q, want remaining-time text", got)
	}
	if _, ok := first["detail_desc"].([]any); !ok {
		t.Fatalf("detail_desc = %T, want array", first["detail_desc"])
	}

	seenSign, seenPerpetual := false, false
	for _, raw := range rows {
		row := dataMap(t, raw)
		switch row["activity_id"] {
		case "qiandao":
			seenSign = true
			if row["time"] != "每日" {
				t.Fatalf("sign time = %v, want 每日", row["time"])
			}
		case "weilibao":
			seenPerpetual = true
			if got, _ := toInt64(row["remain_time"]); got != springForeverRemain {
				t.Fatalf("perpetual remain_time = %d, want %d", got, springForeverRemain)
			}
			if row["time"] != "永久" {
				t.Fatalf("perpetual time = %v, want 永久", row["time"])
			}
		}
	}
	if !seenSign || !seenPerpetual {
		t.Fatalf("sign=%v perpetual=%v, want both in list", seenSign, seenPerpetual)
	}

	status := mustData(t, env.call(t, "GET", "/api/v5/get_spring_festival_status/32", nil))
	if got, _ := status["activity_id"].(string); got != "weilibao" {
		t.Fatalf("status activity_id = %v, want weilibao", status["activity_id"])
	}
	if got := dataInt(t, status, "status"); got != 1 {
		t.Fatalf("status = %d, want 1", got)
	}
	if got := dataInt(t, status, "start"); got <= 0 {
		t.Fatalf("start = %d, want unix seconds", got)
	}
	if got := dataInt(t, status, "end"); got <= 0 {
		t.Fatalf("end = %d, want unix seconds", got)
	}

	missing := env.call(t, "GET", "/api/v5/get_spring_festival_status/999", nil)
	if code := errcode(missing); code != 1 {
		t.Fatalf("missing activity errcode = %d, want 1", code)
	}
	if message, _ := missing["errmsg"].(string); message != "活动不存在" {
		t.Fatalf("missing activity errmsg = %q, want 活动不存在", message)
	}
}

func TestXianshiLegacyGiftList(t *testing.T) {
	doc := defaultRoleDoc()
	doc[stateKey] = `{"calendar":{"point":7}}`
	env := newTestEnv(t, doc)

	data := mustData(t, env.call(t, "GET", "/api/v5/get_xianshilibao_gift_list", nil))
	if got := dataInt(t, data, "total"); got != 7 {
		t.Fatalf("total = %d, want 7", got)
	}
	rows := dataList(t, data, "list")
	if len(rows) != 4 {
		t.Fatalf("gift list length = %d, want 4", len(rows))
	}
	want := []string{"xianshilibaoleiji1", "xianshilibaoleiji2", "xianshilibaoleiji3", "xianshilibaoleiji4"}
	wantPoints := []int64{2, 3, 5, 10}
	for i, raw := range rows {
		row := dataMap(t, raw)
		if got, _ := row["item_id"].(string); got != want[i] {
			t.Fatalf("row %d item_id = %v, want %s", i, row["item_id"], want[i])
		}
		if got := dataInt(t, row, "points"); got != wantPoints[i] {
			t.Fatalf("row %d points = %d, want %d", i, got, wantPoints[i])
		}
	}
}

func TestDuanwuTestRoutesProductionGate(t *testing.T) {
	env := newTestEnvWith(t, nil, WithProduction(true))
	env.now = time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)

	for _, path := range []string{"/api/v5/test_delete_my_point", "/api/v5/test_gen_all_point"} {
		status, _ := env.status(t, testAccount, "GET", path, nil)
		if status != 404 {
			t.Fatalf("%s production status = %d, want 404", path, status)
		}
	}

	const testUUID = "acct-festival-fzjhtest"
	doc := defaultRoleDoc()
	doc[stateKey] = `{"duanwu":{"day":"` + env.now.Format("2006-01-02") + `","point":12}}`
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding role document: %v", err)
	}
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testUUID,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  raw,
	}); err != nil {
		t.Fatalf("seeding fzjhtest account: %v", err)
	}

	gen := env.callAs(t, testUUID, "GET", "/api/v5/test_gen_all_point", nil)
	if code := errcode(gen); code != 0 {
		t.Fatalf("test_gen_all_point errcode = %d, want 0", code)
	}
	if rows, ok := gen["data"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("test_gen_all_point data = %v, want empty array", gen["data"])
	}

	deleted := env.callAs(t, testUUID, "GET", "/api/v5/test_delete_my_point", nil)
	if code := errcode(deleted); code != 0 {
		t.Fatalf("test_delete_my_point errcode = %d, want 0", code)
	}
	if _, exists := deleted["data"]; exists {
		t.Fatalf("test_delete_my_point data = %v, want omitted", deleted["data"])
	}

	again := env.callAs(t, testUUID, "GET", "/api/v5/test_delete_my_point", nil)
	if code := errcode(again); code != 1 {
		t.Fatalf("second test_delete_my_point errcode = %d, want 1", code)
	}

	role, err := env.roles.Load(t.Context(), testUUID, testUserID)
	if err != nil {
		t.Fatalf("loading fzjhtest role: %v", err)
	}
	var st state
	if err := json.Unmarshal([]byte(role.String(stateKey)), &st); err != nil {
		t.Fatalf("decoding fzjhtest state: %v", err)
	}
	if st.Duanwu.Day != "" || st.Duanwu.Point != 0 {
		t.Fatalf("duanwu state after delete = %+v, want cleared", st.Duanwu)
	}
}
