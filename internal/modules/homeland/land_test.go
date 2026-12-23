package homeland

import (
	json "encoding/json/v2"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

const otherLandAccount = "acct-land-competitor"

func TestSharedLandAuctionSurvivesRestart(t *testing.T) {
	t.Parallel()
	const dpID = "yangzhou057"
	path := filepath.Join(t.TempDir(), "shared-auction.db")
	env, closeEnv := openTestEnv(t, path, false)
	first := defaultRoleDoc()
	first["items"] = []any{map[string]any{"itemId": "dq_" + dpID, "count": 1}}
	env.seed(t, first)
	other := defaultRoleDoc()
	other["name"] = "竞价侠客"
	// A legacy array save uses the same user ID under a different account.
	raw, err := json.Marshal([]any{other, map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: otherLandAccount, UserID: testUserID, SlotIndex: 1, Document: raw,
	}); err != nil {
		t.Fatal(err)
	}

	firstBid := mustData(t, bidOnLand(t, env, testAccount, dpID, 25000))
	deadline := dataInt(t, firstBid, "surplusTime")
	firstRow := landStorePlot(t, env, otherLandAccount, dpID)
	if got := dataInt(t, firstRow, "high_price"); got != 25000 {
		t.Fatalf("other account sees bid price %d, want 25000", got)
	}
	info := mustData(t, callLand(t, env, otherLandAccount, http.MethodPost, pathLandInfoByDP, map[string]any{"dpId": dpID}))
	if dataInt(t, info, "bid_state") != 0 || dataInt(t, info, "state") != 2 {
		t.Fatalf("unexpected public and personal auction states: %v", info)
	}
	if rows := bidRows(t, env, otherLandAccount); len(rows) != 0 {
		t.Fatalf("other bidder's escrow leaked: %v", rows)
	}
	if low := bidOnLand(t, env, otherLandAccount, dpID, 25000); intAt(low, "errcode") != 2 {
		t.Fatalf("equal bid should fail: %v", low)
	}

	env.now = time.Unix(deadline-1800, 0)
	secondBid := mustData(t, bidOnLand(t, env, otherLandAccount, dpID, 26000))
	extended := dataInt(t, secondBid, "surplusTime")
	if extended != deadline+1800 || dataInt(t, secondBid, "remove_point") != 26000 {
		t.Fatalf("wrong extension or escrow: %v, original deadline %d", secondBid, deadline)
	}
	closeEnv()
	env, closeEnv = openTestEnv(t, path, false)
	env.now = time.Unix(deadline+1, 0)
	row := onlyBid(t, env, testAccount)
	if row["high_name"] != "竞价侠客" || dataInt(t, row, "surplusTime") != extended || dataInt(t, row, "bid_state") != 1 {
		t.Fatalf("restart lost extended public deadline or leader: %v", row)
	}
	claimBody := map[string]any{"dpId": dpID}
	if response := callLand(t, env, otherLandAccount, http.MethodPost, pathGetBiddingLand, claimBody); intAt(response, "errcode") != 1 {
		t.Fatalf("claimed land before extended deadline: %v", response)
	}

	env.now = time.Unix(extended+1, 0)
	if row := onlyBid(t, env, testAccount); dataInt(t, row, "bid_state") != 3 || dataInt(t, row, "return_point") != 25000 {
		t.Fatalf("wrong losing bid after restart: %v", row)
	}
	claims := make(chan string, 3)
	var workers sync.WaitGroup
	for _, account := range []string{testAccount, otherLandAccount, otherLandAccount} {
		workers.Go(func() {
			if _, err := env.service.GetBiddingLand(t.Context(), account, testUserID, dpID); err == nil {
				claims <- account
			} else if _, _, ok := failMessage(err); !ok {
				t.Errorf("claim %q failed outside business logic: %v", account, err)
			}
		})
	}
	workers.Wait()
	close(claims)
	if len(claims) != 1 || <-claims != otherLandAccount {
		t.Fatal("exactly one claim should succeed, for the highest bidder")
	}
	refund := mustData(t, callLand(t, env, testAccount, http.MethodPost, pathBiddingReturnPoint, claimBody))
	if got := dataInt(t, refund, "return_point"); got != 25000 {
		t.Fatalf("loser got %d back, want 25000", got)
	}

	closeEnv()
	env, _ = openTestEnv(t, path, false)
	env.now = time.Unix(extended+2, 0)
	owned := landStorePlot(t, env, testAccount, dpID)
	if dataInt(t, owned, "state") != 3 || owned["high_name"] != "竞价侠客" {
		t.Fatalf("public ownership missing after restart: %v", owned)
	}
	for _, endpoint := range []string{pathMoveHomeLand, pathRecycleLand, pathBiddingReturnPoint} {
		if response := callLand(t, env, testAccount, http.MethodPost, endpoint, claimBody); intAt(response, "errcode") != 1 {
			t.Fatalf("unauthorized or repeated %s succeeded: %v", endpoint, response)
		}
	}
	if response := bidOnLand(t, env, testAccount, dpID, 27000); intAt(response, "errcode") != 1 {
		t.Fatalf("owned plot accepted a bid after restart: %v", response)
	}
	for range 2 {
		move := mustData(t, callLand(t, env, otherLandAccount, http.MethodPost, pathMoveHomeLand, claimBody))
		if dataInt(t, move, "add_yinpiao") != 0 || dataInt(t, move, "remove_yuanbao") != 0 {
			t.Fatalf("initial or repeated move changed balances: %v", move)
		}
	}
	for account, want := range map[string]int64{testAccount: 50000, otherLandAccount: 24000} {
		query := mustData(t, callLand(t, env, account, http.MethodGet, pathQueryBiddingInfo, nil))
		if got := dataInt(t, query, "point"); got != want {
			t.Fatalf("account %q balance = %d, want %d", account, got, want)
		}
	}
}

func TestSharedLandPurchaseAffairClaimsOnce(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	env.seedAccount(t, otherLandAccount, defaultRoleDoc())
	const dpID = "yangzhou060"
	const price = 48000
	requests := map[string]int64{}
	for _, account := range []string{testAccount, otherLandAccount} {
		body := map[string]any{
			"affair_id":  5,
			"affair_val": map[string]any{"dpId": dpID, "number": price, "currency": "yinpiao"},
		}
		push := mustData(t, callLand(t, env, account, http.MethodPost, pathPushAffair, body))
		requests[account] = dataInt(t, push, "id")
	}
	env.now = env.now.Add(2 * time.Minute)
	claims := make(chan string, 2)
	var workers sync.WaitGroup
	for account, aid := range requests {
		workers.Go(func() {
			_, err := env.service.ProcessAffair(t.Context(), account, testUserID, testMid, aid, "process", new(int64(1)))
			if err == nil {
				claims <- account
			} else if _, _, ok := failMessage(err); !ok {
				t.Errorf("purchase claim for %q failed outside business logic: %v", account, err)
			}
		})
	}
	workers.Wait()
	close(claims)
	if len(claims) != 1 {
		t.Fatalf("%d successful claims, want 1", len(claims))
	}
	winner := <-claims
	loser := testAccount
	if winner == testAccount {
		loser = otherLandAccount
	}
	refundBody := map[string]any{"aid": requests[loser], "deal_type": "process", "process_type": 2}
	refund := mustData(t, callLand(t, env, loser, http.MethodPost, pathProcessAffair, refundBody))
	if dataInt(t, refund, "number") != price {
		t.Fatalf("losing request got wrong refund: %v", refund)
	}
	if response := callLand(t, env, loser, http.MethodPost, pathProcessAffair, refundBody); intAt(response, "errcode") != 1 {
		t.Fatalf("repeat refund succeeded: %v", response)
	}
	body := map[string]any{"dpId": dpID}
	if response := callLand(t, env, loser, http.MethodPost, pathRecycleLand, body); intAt(response, "errcode") != 1 {
		t.Fatalf("other account recycled the winning deed: %v", response)
	}
	mustData(t, callLand(t, env, winner, http.MethodPost, pathRecycleLand, body))
	if got := dataInt(t, landStorePlot(t, env, loser, dpID), "state"); got != 1 {
		t.Fatalf("recycled plot state = %d, want 1", got)
	}
}

func TestSharedLandConcurrentEqualBids(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	env.seedAccount(t, otherLandAccount, defaultRoleDoc())
	const dpID = "yangzhou057"
	const price = 25000
	codes := make(chan int, 2)
	var workers sync.WaitGroup
	for _, account := range []string{testAccount, otherLandAccount} {
		workers.Go(func() {
			_, code, err := env.service.BiddingLand(t.Context(), account, testUserID, dpID, "npc1", price)
			if err != nil && code != 2 {
				t.Errorf("unexpected error for bid by %q: %v", account, err)
			}
			codes <- code
		})
	}
	workers.Wait()
	if a, b := <-codes, <-codes; min(a, b) != 0 || max(a, b) != 2 {
		t.Fatalf("bid outcomes = %d and %d, want one winner and one low-bid error", a, b)
	}
	var total int64
	for _, account := range []string{testAccount, otherLandAccount} {
		query := mustData(t, callLand(t, env, account, http.MethodGet, pathQueryBiddingInfo, nil))
		total += dataInt(t, query, "point")
	}
	if total != 100000-price {
		t.Fatalf("combined yinpiao = %d, want one debit of %d", total, price)
	}
}

func TestSharedLandAuctionExpiresWithoutPromotingLoser(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	env.seedAccount(t, otherLandAccount, defaultRoleDoc())
	const dpID = "yangzhou057"
	mustData(t, bidOnLand(t, env, testAccount, dpID, 25000))
	mustData(t, bidOnLand(t, env, otherLandAccount, dpID, 26000))
	env.now = env.now.Add((bidWindow + claimWindow + 1) * time.Second)
	body := map[string]any{"dpId": dpID}
	if response := callLand(t, env, otherLandAccount, http.MethodPost, pathGetBiddingLand, body); intAt(response, "errcode") != 1 {
		t.Fatalf("expired auction deed claimed: %v", response)
	}
	mustData(t, callLand(t, env, otherLandAccount, http.MethodPost, pathBiddingReturnPoint, body))
	if row := onlyBid(t, env, testAccount); dataInt(t, row, "bid_state") != 3 || dataInt(t, row, "high_price") != 26000 {
		t.Fatalf("refunding highest bidder changed the closed result: %v", row)
	}
	mustData(t, bidOnLand(t, env, otherLandAccount, dpID, 27000))
	mustData(t, callLand(t, env, testAccount, http.MethodPost, pathBiddingReturnPoint, body))
	if got := dataInt(t, landStorePlot(t, env, testAccount, dpID), "high_price"); got != 27000 {
		t.Fatalf("old refund changed new auction high price to %d", got)
	}
}

func TestSharedLandMoveReleasesPreviousPlot(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	env.seedAccount(t, otherLandAccount, defaultRoleDoc())
	const previous, next = "yangzhou057", "yangzhou059"
	if err := env.service.update(t.Context(), testAccount, testUserID, func(role *roledata.Role, st *state) error {
		setHomeLand(role, previous, "旧宅")
		st.OnLand = &onLand{DPID: previous, MovedAt: env.now.Add(-48 * time.Hour).Unix(), Mid: testMid}
		st.Owned = append(st.Owned, next)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"dpId": next, "mid": testMid}
	moved := mustData(t, env.call(t, http.MethodPost, pathMoveHomeLand, body))
	if dataInt(t, moved, "add_yinpiao") != 12000 || dataInt(t, moved, "remove_yuanbao") != 50 {
		t.Fatalf("wrong settlement for previous plot: %v", moved)
	}
	retry := mustData(t, env.call(t, http.MethodPost, pathMoveHomeLand, body))
	if dataInt(t, retry, "add_yinpiao") != 0 || dataInt(t, retry, "remove_yuanbao") != 0 {
		t.Fatalf("retry repeated settlement: %v", retry)
	}
	got, err := env.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
	if err != nil || got != 19950 || env.yinpiao(t) != 62000 {
		t.Fatalf("balances after moving: yuanbao = %d (%v), yinpiao = %d", got, err, env.yinpiao(t))
	}
	if got := dataInt(t, landStorePlot(t, env, otherLandAccount, next), "state"); got != 3 {
		t.Fatalf("new plot state = %d, want 3", got)
	}
	mustData(t, bidOnLand(t, env, otherLandAccount, previous, 25000))
}

func TestSharedLandPrefersBoundLegacyOwner(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	const dpID = "yangzhou057"
	other := defaultRoleDoc()
	other["name"] = "老地契主人"
	other["Homeland"] = map[string]any{
		"fq": map[string]any{"fqId": "yangzhou001", "mid": testMid, "dpId": dpID},
	}
	env.seedAccount(t, otherLandAccount, other)
	if err := env.service.update(t.Context(), testAccount, testUserID, func(_ *roledata.Role, st *state) error {
		st.Owned = append(st.Owned, dpID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	row := landStorePlot(t, env, testAccount, dpID)
	if row["high_name"] != "老地契主人" || dataInt(t, row, "state") != 3 {
		t.Fatalf("public store did not prefer the bound legacy owner: %v", row)
	}
	body := map[string]any{"dpId": dpID}
	if code, _ := mustFail(t, env.call(t, http.MethodPost, pathMoveHomeLand, body)); code != 1 {
		t.Fatalf("duplicate legacy deed got move result %d, want 1", code)
	}
	mustData(t, callLand(t, env, otherLandAccount, http.MethodPost, pathMoveHomeLand, body))
}

func TestSharedLandKeepsVillageAddressesPrivate(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	env.seedAccount(t, otherLandAccount, defaultRoleDoc())
	body := map[string]any{"fqId": defaultFqID, "npcId": "npc1"}
	first := mustData(t, env.call(t, http.MethodPost, pathBuyHomeland, body))
	second := mustData(t, callLand(t, env, otherLandAccount, http.MethodPost, pathBuyHomeland, body))
	if first["location"] == "" || first["location"] != second["location"] {
		t.Fatalf("personal village addresses should be independently allocated: %v, %v", first, second)
	}
}

func callLand(t *testing.T, env *testEnv, account, method, endpoint string, body map[string]any) map[string]any {
	t.Helper()
	response, status := env.callAs(t, method, endpoint, body, account)
	if response == nil {
		t.Fatalf("%s %s returned HTTP %d", method, endpoint, status)
	}
	return response
}

func bidOnLand(t *testing.T, env *testEnv, account, dpID string, price int64) map[string]any {
	t.Helper()
	return callLand(t, env, account, http.MethodPost, pathBiddingLand, map[string]any{
		"dpId": dpID, "price": price, "npcId": "npc1",
	})
}

func landStorePlot(t *testing.T, env *testEnv, account, dpID string) map[string]any {
	t.Helper()
	data := mustData(t, callLand(t, env, account, http.MethodPost, pathLandStoreList, map[string]any{"fbId": "fb301"}))
	rows, _ := data["list"].([]any)
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok && row["dpId"] == dpID {
			return row
		}
	}
	t.Fatalf("plot %q missing from the public store", dpID)
	return nil
}

func bidRows(t *testing.T, env *testEnv, account string) []any {
	t.Helper()
	query := mustData(t, callLand(t, env, account, http.MethodGet, pathQueryBiddingInfo, nil))
	rows, ok := query["list"].([]any)
	if !ok {
		t.Fatalf("invalid auction status list: %v", query)
	}
	return rows
}

func onlyBid(t *testing.T, env *testEnv, account string) map[string]any {
	t.Helper()
	rows := bidRows(t, env, account)
	if len(rows) != 1 {
		t.Fatalf("expected one personal bid for %s, got %v", account, rows)
	}
	row, _ := rows[0].(map[string]any)
	return row
}
