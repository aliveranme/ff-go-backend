package tasksystem

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// TestZhipaiSingleLedgerAssignAndClaim 覆盖 G2-134/G2-146/G3-21/G6-34:
// 候选校验、按候选 reward 扣费、单一 _tasksystem.zhipai 账、指派人与被指派人
// 双向记录投影、被指派人按同一 reward_id 幂等领奖。
func TestZhipaiSingleLedgerAssignAndClaim(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	env.seedPeers(t, 5)

	// 给主角色加碎银, 覆盖 money 费用的候选。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("money", 100000)
		return nil
	}); err != nil {
		t.Fatalf("seeding money: %v", err)
	}
	beforeYuanbao, err := env.ledger.Balance(t.Context(), testAccount, "1", wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
	}

	listResp := env.call(t, "/api/v5/get_same_menpai_user_list", map[string]any{
		"type": 0, "menpai": "huashan", "task_level": 2,
		"task_name": "师门任务", "task_id": "task-teacher-1",
	})
	list := mustData(t, listResp)
	rows, ok := list["user_list"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("menpai user_list = %v, want candidates", list["user_list"])
	}
	first := rows[0].(map[string]any)
	hireID := numberAt(first, "userid")
	reward := first["reward"].(map[string]any)
	var rewardKey string
	var rewardNum int64
	for key, value := range reward {
		rewardKey = key
		rewardNum = numberAt(map[string]any{"v": value}, "v")
	}
	hireText := itoa64(hireID)

	added := mustData(t, env.call(t, "/api/v5/add_zhipai_task_record", map[string]any{
		"hire_userid": hireText, "my_lv": 600,
	}))
	recordID := textAt(added, "record_id")
	if recordID == "" {
		t.Fatal("add_zhipai_task_record returned empty record_id")
	}

	// 费用真扣: 元宝走钱包, 碎银走角色档。
	if rewardKey == wallet.AccountCurrency {
		after, err := env.ledger.Balance(t.Context(), testAccount, "1", wallet.AccountCurrency)
		if err != nil {
			t.Fatalf("reading yuanbao: %v", err)
		}
		if after != beforeYuanbao-rewardNum {
			t.Fatalf("yuanbao after assign = %d, want %d", after, beforeYuanbao-rewardNum)
		}
	} else {
		role, err := env.roles.Load(t.Context(), testAccount, testUserID)
		if err != nil {
			t.Fatalf("loading role: %v", err)
		}
		if got := role.Currency("money"); got != 100000-rewardNum {
			t.Fatalf("money after assign = %d, want %d", got, 100000-rewardNum)
		}
	}

	// 指派方视角: 发出的记录 reward=[] 且 is_get=nil。
	sentResp := env.callGet(t, "/api/v5/get_zhipai_task_record", nil)
	sentRows := mustArray(t, sentResp)
	if len(sentRows) != 1 {
		t.Fatalf("assigner record list = %d, want 1", len(sentRows))
	}
	sentRow := sentRows[0].(map[string]any)
	if sentRow["is_get"] != nil {
		t.Fatalf("assigner is_get = %v, want nil", sentRow["is_get"])
	}
	if rewardList, ok := sentRow["reward"].([]any); !ok || len(rewardList) != 0 {
		t.Fatalf("assigner reward = %v, want []", sentRow["reward"])
	}

	// 被指派人视角 (同门 peer1, userid=2 或候选命中的那个): 能看到 reward 与 is_get=N。
	peerAccount := "peer" + itoa64(hireID-1)
	peerRoster := env.callAs(t, peerAccount, hireID, "GET", "/api/v5/get_zhipai_task_record", nil)
	peerRows := mustArray(t, peerRoster)
	if len(peerRows) != 1 {
		t.Fatalf("assignee record list = %d, want 1 (%v)", len(peerRows), peerRoster)
	}
	peerRow := peerRows[0].(map[string]any)
	if peerRow["is_get"] != "N" {
		t.Fatalf("assignee is_get = %v, want N", peerRow["is_get"])
	}
	peerReward, ok := peerRow["reward"].(map[string]any)
	if !ok || numberAt(peerReward, rewardKey) != rewardNum {
		t.Fatalf("assignee reward = %v, want {%s:%d}", peerRow["reward"], rewardKey, rewardNum)
	}

	// 被指派人领奖: 只入账一次, 重放失败。
	claimed := mustData(t, env.callAs(t, peerAccount, hireID, "POST", "/api/v5/get_zhipai_task_reward",
		map[string]any{"reward_id": recordID}))
	if numberAt(claimed, rewardKey) != rewardNum {
		t.Fatalf("claimed reward = %v, want %s=%d", claimed, rewardKey, rewardNum)
	}
	replay := env.callAs(t, peerAccount, hireID, "POST", "/api/v5/get_zhipai_task_reward",
		map[string]any{"reward_id": recordID})
	if numberAt(replay, "errcode") == 0 {
		t.Fatalf("reward replay accepted: %v", replay)
	}
	// 指派方不能领取给别人的奖励。
	notMine := env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": recordID})
	if numberAt(notMine, "errcode") == 0 {
		t.Fatalf("assigner claimed assignee reward: %v", notMine)
	}
}

// TestZhipaiRejectsForeignHireAndIdempotentRecordID 防止伪造候选与重复指派扣费。
func TestZhipaiRejectsForeignHireAndIdempotentRecordID(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	env.seedPeers(t, 5)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetInt("money", 100000)
		return nil
	}); err != nil {
		t.Fatalf("seeding money: %v", err)
	}
	listResp := env.call(t, "/api/v5/get_same_menpai_user_list", map[string]any{
		"type": 0, "menpai": "huashan", "task_level": 2,
		"task_name": "师门任务", "task_id": "task-teacher-1",
	})
	rows := mustData(t, listResp)["user_list"].([]any)
	first := rows[0].(map[string]any)
	hireID := numberAt(first, "userid")

	// 不在当日候选列表的 userid 拒绝。
	unknown := env.call(t, "/api/v5/add_zhipai_task_record", map[string]any{
		"hire_userid": "999999", "my_lv": 600,
	})
	if numberAt(unknown, "errcode") != 1 {
		t.Fatalf("unknown hire response = %v, want errcode 1", unknown)
	}
	// 显式 record_id 重发幂等, 不重复扣费/计数。
	firstBody := map[string]any{"hire_userid": itoa64(hireID), "my_lv": 600, "record_id": "rec-fixed"}
	created := mustData(t, env.call(t, "/api/v5/add_zhipai_task_record", firstBody))
	if textAt(created, "record_id") != "rec-fixed" {
		t.Fatalf("record_id = %v", created["record_id"])
	}
	roleBefore, _ := env.roles.Load(t.Context(), testAccount, testUserID)
	moneyBefore := roleBefore.Currency("money")
	again := mustData(t, env.call(t, "/api/v5/add_zhipai_task_record", firstBody))
	if textAt(again, "record_id") != "rec-fixed" {
		t.Fatalf("idempotent record_id = %v", again["record_id"])
	}
	roleAfter, _ := env.roles.Load(t.Context(), testAccount, testUserID)
	if got := roleAfter.Currency("money"); got != moneyBefore {
		t.Fatalf("idempotent resend changed money %d -> %d", moneyBefore, got)
	}
}

func itoa64(value int64) string {
	if value == 0 {
		return "0"
	}
	neg := value < 0
	if neg {
		value = -value
	}
	var buf [24]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func textAt(object map[string]any, key string) string {
	text, _ := object[key].(string)
	return text
}

// mustArray 断言 errcode 为 0 且 data 是数组 (get_zhipai_task_record 客户端按 ipairs 读)。
func mustArray(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := numberAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %v, response = %v", response["errcode"], response)
	}
	list, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response = %v)", response["data"], response)
	}
	return list
}
