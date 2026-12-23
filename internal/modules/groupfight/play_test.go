package groupfight

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestLocalRoomSurvivesRestartWithEqualRoleIDs(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "room.db")
	clock := newFakeClock()
	const otherAccount = "other-groupfight"
	const outsiderAccount = "outside-groupfight"
	const userID = int64(42)

	var mu sync.Mutex
	attempted := map[string]int{}
	published := map[string]Notification{}
	sink := WithNotificationSink(func(_ context.Context, notice Notification) error {
		mu.Lock()
		defer mu.Unlock()
		attempted[notice.Key]++
		published[notice.Key] = notice
		return nil
	})
	first := openTestEnv(t, path, clock, sink)
	first.seedRole(t, testAccount, userID, "甲")
	first.seedRole(t, otherAccount, userID, "乙")
	first.seedRole(t, outsiderAccount, userID, "丙")
	home := first.join(t, userID)
	roomID := stringAt(objectAt(t, home, "room"), "room_id")
	opp := mustData(t, first.callAs(t, otherAccount, userID, http.MethodGet, "/api/v5/join_room", nil))
	if got := stringAt(objectAt(t, opp, "room"), "room_id"); got != roomID {
		t.Fatalf("second account joined %q, want %q", got, roomID)
	}
	opponentUID := stringAt(objectAt(t, opp, "user"), "uid")
	if opponentUID == strconv.FormatInt(userID, 10) || opponentUID == "" {
		t.Fatalf("equal role ids need distinct room identifiers, got %q", opponentUID)
	}

	for i := range groupSize - 2 {
		account := fmt.Sprintf("participant-%d", i)
		first.seedRole(t, account, userID, account)
		mustData(t, first.callAs(t, account, userID, http.MethodGet, "/api/v5/join_room", nil))
	}
	outsider := mustData(t, first.callAs(t, outsiderAccount, userID, http.MethodGet, "/api/v5/join_room", nil))
	if got := stringAt(objectAt(t, outsider, "room"), "room_id"); got == roomID {
		t.Fatal("room admitted an eighth member")
	}
	first.stop()

	second := openTestEnv(t, path, clock, sink)
	board := mustData(t, second.callAs(t, otherAccount, userID, http.MethodGet, "/api/v5/get_roomsort", nil))
	if got := stringAt(objectAt(t, board, "room"), "room_id"); got != roomID {
		t.Fatalf("room after process restart = %q, want %q", got, roomID)
	}
	if got := len(listAt(t, board, "userlist")); got != groupSize {
		t.Fatalf("board after process restart contains %d roles, want %d", got, groupSize)
	}
	start := map[string]any{"opp_userid": opponentUID, "action": "startFight"}
	found := mustData(t, second.call(t, userID, http.MethodPost, "/api/v5/fight_process", start))
	if got := stringAt(found, "name"); got != "乙" {
		t.Fatalf("opponent name = %q, want account B's role", got)
	}
	start["off_line"] = false
	mustErr(t, second.callAs(t, outsiderAccount, userID, http.MethodPost, "/api/v5/fight_process", start), codeBusiness)
	upload := map[string]any{"opp_userid": opponentUID, "action": "uploadFight", "ret": "win"}
	mustErr(t, second.callAs(t, outsiderAccount, userID, http.MethodPost, "/api/v5/fight_process", upload), codeBusiness)
	result := mustData(t, second.call(t, userID, http.MethodPost, "/api/v5/fight_process", upload))
	delete(result, "dataVer")
	second.stop()

	third := openTestEnv(t, path, clock, sink)
	replay := mustData(t, third.call(t, userID, http.MethodPost, "/api/v5/fight_process", upload))
	delete(replay, "dataVer")
	if !reflect.DeepEqual(replay, result) {
		t.Fatalf("replayed result = %v, want %v", replay, result)
	}
	if st := third.state(t, userID); st.HomeFightTimes != 1 || st.Points != 100 || st.Jiuchou != 2 {
		t.Fatalf("home score after replay = %+v", st)
	}
	if st := third.stateAs(t, otherAccount, userID); st.Jiuchou != 0 || st.HomeFightTimes != 0 {
		t.Fatalf("the other account's role was not the distinct opponent: %+v", st)
	}
	if st := third.stateAs(t, outsiderAccount, userID); st.Points != 0 || st.Jiuchou != 1 {
		t.Fatalf("unauthorized fight changed outside role: %+v", st)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(published) != groupSize+2 {
		t.Fatalf("published %d notices, want %d", len(published), groupSize+2)
	}
	seen := map[string]int{}
	for key, notice := range published {
		if attempted[key] != 1 || notice.UserID != userID || notice.Title == "" || notice.Text == "" {
			t.Fatalf("published notice %q %+v, attempted %d times", key, notice, attempted[key])
		}
		seen[notice.AccountID]++
	}
	if seen[testAccount] != 2 || seen[otherAccount] != 2 || seen[outsiderAccount] != 0 {
		t.Fatalf("notice recipients = %v", seen)
	}
}

func TestFailedOpponentWriteRollsBackBattleAndNotices(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var delivered int
	env := openTestEnv(t, filepath.Join(t.TempDir(), "rollback.db"), newFakeClock(),
		WithNotificationSink(func(_ context.Context, _ Notification) error {
			mu.Lock()
			defer mu.Unlock()
			delivered++
			return nil
		}))
	env.seedRole(t, testAccount, 42, "甲")
	env.seedRole(t, testAccount, 43, "乙")
	env.join(t, 42)
	env.join(t, 43)
	if err := env.roles.InTransaction(t.Context(), nil, func(tx *roledata.Transaction) error {
		_, err := tx.SQL.ExecContext(t.Context(), `CREATE TRIGGER fail_opponent_write
			BEFORE UPDATE OF document ON role_saves WHEN NEW.userid = 43
			BEGIN SELECT RAISE(ABORT, 'simulated save failure'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	upload := map[string]any{"opp_userid": 43, "action": "uploadFight", "ret": "win"}
	mustErr(t, env.call(t, 42, http.MethodPost, "/api/v5/fight_process", upload), codeInternal)
	if home := env.state(t, 42); home.HomeFightTimes != 0 || home.LastReport != nil || home.Points != 0 {
		t.Fatalf("partially committed result: %+v", home)
	}
	if opponent := env.state(t, 43); opponent.Jiuchou != 1 {
		t.Fatalf("partially committed opponent state: %+v", opponent)
	}
	mu.Lock()
	defer mu.Unlock()
	if delivered != 0 {
		t.Fatalf("publishing after the failed transaction delivered %d notices", delivered)
	}
}

func TestBattleNoticeRetryAfterRestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pending.db")
	clock := newFakeClock()
	var mu sync.Mutex
	attempts := map[string]int{}
	var pendingKey string
	first := openTestEnv(t, path, clock, WithNotificationSink(func(_ context.Context, notice Notification) error {
		mu.Lock()
		defer mu.Unlock()
		attempts[notice.Key]++
		if notice.UserID == 43 {
			pendingKey = notice.Key
			return errors.New("simulated mailbox failure")
		}
		return nil
	}))
	first.seedRole(t, testAccount, 42, "甲")
	first.seedRole(t, testAccount, 43, "乙")
	first.join(t, 42)
	first.join(t, 43)
	upload := map[string]any{"opp_userid": 43, "action": "uploadFight", "ret": "lose"}
	mustData(t, first.call(t, 42, http.MethodPost, "/api/v5/fight_process", upload))
	if st := first.state(t, 42); st.HomeFightTimes != 1 || st.Points != 5 {
		t.Fatalf("score was not committed before delivery failure: %+v", st)
	}
	if st := first.state(t, 43); st.Points != 10 {
		t.Fatalf("opponent score was not committed before delivery failure: %+v", st)
	}
	first.stop()

	second := openTestEnv(t, path, clock, WithNotificationSink(func(_ context.Context, notice Notification) error {
		mu.Lock()
		defer mu.Unlock()
		attempts[notice.Key]++
		return nil
	}))
	var recordedFailure string
	if err := second.roles.InTransaction(t.Context(), nil, func(tx *roledata.Transaction) error {
		return tx.SQL.QueryRowContext(t.Context(), `SELECT last_error FROM groupfight_notices WHERE notice_key = ?`,
			pendingKey).Scan(&recordedFailure)
	}); err != nil || recordedFailure != "simulated mailbox failure" {
		t.Fatalf("persisted delivery failure = %q, error = %v", recordedFailure, err)
	}
	mustData(t, second.call(t, 42, http.MethodPost, "/api/v5/fight_process", upload))
	mustData(t, second.call(t, 42, http.MethodGet, "/api/v5/get_roomsort", nil))
	if st := second.state(t, 42); st.HomeFightTimes != 1 || st.Points != 5 {
		t.Fatalf("notification retry changed the result: %+v", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if pendingKey == "" || len(attempts) != 2 || attempts[pendingKey] != 2 {
		t.Fatalf("pending notice key %q, attempts = %v", pendingKey, attempts)
	}
	for key, count := range attempts {
		if key != pendingKey && count != 1 {
			t.Fatalf("already delivered key %q called %d times", key, count)
		}
	}
}
