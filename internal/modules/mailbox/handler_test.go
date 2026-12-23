package mailbox

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type httpEnv struct {
	proto   *protocol.Store
	server  *httptest.Server
	db      *sql.DB
	store   *Store
	saves   *saves.Store
	service *Service
}

func newHTTPEnv(t *testing.T) *httpEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "mailbox-http.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}

	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	mailboxMod := New(db, roledata.New(savesMod.Store()), walletMod.Ledger(), proto, log)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: mailboxMod.Name(), FS: mailboxMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}

	mux := http.NewServeMux()
	mailboxMod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &httpEnv{
		proto: proto, server: server, db: db, store: NewStore(db),
		saves: savesMod.Store(), service: mailboxMod.Service(),
	}
}

func (e *httpEnv) call(t *testing.T, method, path string, body []byte) map[string]any {
	t.Helper()

	var payload io.Reader
	if len(body) > 0 {
		encrypted, err := e.proto.BusinessBytes(body)
		if err != nil {
			t.Fatalf("encrypting request: %v", err)
		}
		payload = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.server.URL+path, payload)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))

	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("posting request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	plain, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

func errcode(t *testing.T, response map[string]any) int64 {
	t.Helper()
	value, ok := response["errcode"].(float64)
	if !ok {
		t.Fatalf("errcode is %T, want number (response: %v)", response["errcode"], response)
	}
	return int64(value)
}

func errMessage(t *testing.T, response map[string]any) string {
	t.Helper()
	message, ok := response["errmsg"].(string)
	if !ok {
		t.Fatalf("errmsg is %T, want string (response: %v)", response["errmsg"], response)
	}
	return message
}

func dataObject(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response: %v)", response["data"], response)
	}
	return data
}

func arrayAt(t *testing.T, object map[string]any, key string) []any {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("missing %q in %v", key, object)
	}
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("%q is %T, want array", key, value)
	}
	return list
}

func numberAt(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("missing %q in %v", key, object)
	}
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%q is %T, want number", key, value)
	}
	return int64(number)
}

func TestNoticeAppearsUnreadInClientMailbox(t *testing.T) {
	env := newHTTPEnv(t)
	const title = "组队通知"
	const text = "房间已满"
	if _, err := env.service.EnqueueNotice(t.Context(), Notice{
		AccountID: testAccount, UserID: testUserID, Key: "room:1:full", Title: title, Text: text,
	}); err != nil {
		t.Fatalf("EnqueueNotice() error = %v", err)
	}

	findNotice := func() map[string]any {
		t.Helper()
		response := env.call(t, http.MethodGet, pathGetEmailInfo, nil)
		if code := errcode(t, response); code != 0 {
			t.Fatalf("get_email_info errcode = %d (%v)", code, response)
		}
		emails := arrayAt(t, dataObject(t, response), "emailList")
		for _, entry := range emails {
			mail, ok := entry.(map[string]any)
			if ok && mail["title"] == title {
				return mail
			}
		}
		t.Fatalf("notice %q missing from emailList: %v", title, emails)
		return nil
	}

	mail := findNotice()
	if mail["contents"] != text || numberAt(t, mail, "is_read") != Unread || numberAt(t, mail, "is_get") != NotAward {
		t.Fatalf("mailbox notice = %v, want unread text-only notice", mail)
	}
	id := numberAt(t, mail, "id")
	body := strconv.AppendInt([]byte(`{"id":`), id, 10)
	read := env.call(t, http.MethodPost, pathReadEmail, append(body, '}'))
	if code := errcode(t, read); code != 0 {
		t.Fatalf("read_email errcode = %d (%v)", code, read)
	}
	if got := numberAt(t, findNotice(), "is_read"); got != IsRead {
		t.Fatalf("listed notice is_read = %d, want %d", got, IsRead)
	}
}

func TestEncryptedMailboxRoundTrip(t *testing.T) {
	env := newHTTPEnv(t)

	info := env.call(t, http.MethodGet, pathGetEmailInfo, nil)
	if code := errcode(t, info); code != 0 {
		t.Fatalf("get_email_info errcode = %d (%v)", code, info)
	}
	data := dataObject(t, info)
	emails := arrayAt(t, data, "emailList")
	if len(emails) != 3 {
		t.Fatalf("emailList len = %d, want 3", len(emails))
	}
	if got := numberAt(t, data, "emailMaxNum"); got != EmailMaxNum {
		t.Fatalf("emailMaxNum = %d, want %d", got, EmailMaxNum)
	}
	first, ok := emails[0].(map[string]any)
	if !ok {
		t.Fatalf("emailList[0] is %T", emails[0])
	}
	if numberAt(t, first, "id") != 1 || numberAt(t, first, "is_read") != Unread {
		t.Fatalf("emailList[0] = %v", first)
	}
	if got := numberAt(t, first, "expired_time"); got <= 0 {
		t.Fatalf("expired_time = %d, want > 0", got)
	}

	read := env.call(t, http.MethodPost, pathReadEmail, []byte(`{"id":1}`))
	if code := errcode(t, read); code != 0 {
		t.Fatalf("read_email errcode = %d (%v)", code, read)
	}
	readData := dataObject(t, read)
	if numberAt(t, readData, "id") != 1 || numberAt(t, readData, "is_read") != IsRead {
		t.Fatalf("read_email data = %v", readData)
	}
	if readData["title"] != "江湖邮驿·开箱礼" {
		t.Fatalf("read_email title = %v", readData["title"])
	}
	if len(arrayAt(t, readData, "loc_items")) != 1 {
		t.Fatalf("read_email loc_items = %v", readData["loc_items"])
	}

	claim := env.call(t, http.MethodPost, pathGetEmailReward, []byte(`{"id":1}`))
	if code := errcode(t, claim); code != 0 {
		t.Fatalf("get_email_reward errcode = %d (%v)", code, claim)
	}
	claimData := dataObject(t, claim)
	if numberAt(t, claimData, "is_get") != GetAward {
		t.Fatalf("get_email_reward is_get = %v", claimData["is_get"])
	}
	if numberAt(t, claimData, "currencyVersion") != 2 {
		t.Fatalf("currencyVersion = %v, want 2", claimData["currencyVersion"])
	}
	if len(arrayAt(t, claimData, "loc_items")) != 1 ||
		len(arrayAt(t, claimData, "new_currencys")) != 1 ||
		len(arrayAt(t, claimData, "loc_attrs")) != 1 {
		t.Fatalf("get_email_reward data = %v", claimData)
	}
	if claimData["msg"] != "已领取《江湖邮驿·开箱礼》的全部附件" {
		t.Fatalf("msg = %v", claimData["msg"])
	}

	// 重复领取：空附件，不重复发放。
	replay := env.call(t, http.MethodPost, pathGetEmailReward, []byte(`{"id":1}`))
	if code := errcode(t, replay); code != 0 {
		t.Fatalf("get_email_reward replay errcode = %d (%v)", code, replay)
	}
	replayData := dataObject(t, replay)
	for _, key := range []string{"loc_items", "net_items", "loc_attrs", "net_attrs", "new_currencys", "title_items"} {
		if len(arrayAt(t, replayData, key)) != 0 {
			t.Fatalf("replay %s = %v, want empty", key, replayData[key])
		}
	}

	deleteOne := env.call(t, http.MethodGet, pathDeleteEmail+"/3", nil)
	if code := errcode(t, deleteOne); code != 0 {
		t.Fatalf("delete_email errcode = %d (%v)", code, deleteOne)
	}
	missing := env.call(t, http.MethodGet, pathDeleteEmail+"/3", nil)
	if code := errcode(t, missing); code != 2 {
		t.Fatalf("delete_email (missing) errcode = %d (%v)", code, missing)
	}
	if got := errMessage(t, missing); got != "这封邮件已经不在邮驿里了" {
		t.Fatalf("delete_email errmsg = %q", got)
	}

	rewards := env.call(t, http.MethodGet, pathGetEmailRewardsList, nil)
	if code := errcode(t, rewards); code != 0 {
		t.Fatalf("get_email_rewards_list errcode = %d (%v)", code, rewards)
	}
	rewardsData := dataObject(t, rewards)
	if len(arrayAt(t, rewardsData, "new_currencys")) != 1 ||
		len(arrayAt(t, rewardsData, "title_items")) != 1 ||
		len(arrayAt(t, rewardsData, "loc_items")) != 0 {
		t.Fatalf("get_email_rewards_list data = %v", rewardsData)
	}

	all := env.call(t, http.MethodPost, pathGetAllEmailRewards, []byte(`{"retrievables":[],"dataVer":1,"familyId":1,"currencyVersion":2}`))
	if code := errcode(t, all); code != 0 {
		t.Fatalf("get_all_email_rewards errcode = %d (%v)", code, all)
	}
	allData := dataObject(t, all)
	if got := len(arrayAt(t, allData, "is_getList")); got != 1 {
		t.Fatalf("is_getList len = %d, want 1", got)
	}
	if allData["msg"] != "已领取全部邮件附件" {
		t.Fatalf("get_all_email_rewards msg = %v", allData["msg"])
	}
	if len(arrayAt(t, allData, "expired_ids")) != 0 {
		t.Fatalf("expired_ids = %v, want empty", allData["expired_ids"])
	}
	if len(arrayAt(t, allData, "new_currencys")) != 1 || len(arrayAt(t, allData, "title_items")) != 1 {
		t.Fatalf("get_all_email_rewards data = %v", allData)
	}

	empty := env.call(t, http.MethodGet, pathGetEmailRewardsList, nil)
	emptyData := dataObject(t, empty)
	for _, key := range []string{"loc_items", "new_currencys", "title_items"} {
		if len(arrayAt(t, emptyData, key)) != 0 {
			t.Fatalf("after claim all %s = %v, want empty", key, emptyData[key])
		}
	}

	processed := env.call(t, http.MethodGet, pathDeleteProcessed, nil)
	if code := errcode(t, processed); code != 0 {
		t.Fatalf("delete_processed_emails errcode = %d (%v)", code, processed)
	}
	deleteIDs := arrayAt(t, dataObject(t, processed), "delete_ids")
	if len(deleteIDs) != 2 {
		t.Fatalf("delete_ids = %v, want 2 mails", deleteIDs)
	}
	if deleteIDs[0].(float64) != 1 || deleteIDs[1].(float64) != 2 {
		t.Fatalf("delete_ids = %v, want [1 2]", deleteIDs)
	}

	emptied := env.call(t, http.MethodGet, pathGetEmailInfo, nil)
	if code := errcode(t, emptied); code != 0 {
		t.Fatalf("get_email_info (empty) errcode = %d (%v)", code, emptied)
	}
	if len(arrayAt(t, dataObject(t, emptied), "emailList")) != 0 {
		t.Fatalf("emailList after cleanup = %v", dataObject(t, emptied)["emailList"])
	}
}

func TestEncryptedMailboxFailureModes(t *testing.T) {
	env := newHTTPEnv(t)

	if err := env.store.InsertMail(t.Context(), testAccount, testUserID, Mail{
		ID:       900,
		Title:    "过期邮件",
		IsGet:    UngetAward,
		ExpireAt: time.Now().Add(-time.Hour).Unix(),
		Attachments: Attachments{
			LocItems: []Attachment{{ID: "herb", Num: 1, State: ItemUnget}},
		},
	}); err != nil {
		t.Fatalf("InsertMail() error = %v", err)
	}

	readMissing := env.call(t, http.MethodPost, pathReadEmail, []byte(`{"id":999}`))
	if code := errcode(t, readMissing); code != 2 {
		t.Fatalf("read_email missing errcode = %d (%v)", code, readMissing)
	}
	if got := errMessage(t, readMissing); got != "这封邮件已经不在邮驿里了" {
		t.Fatalf("read_email missing errmsg = %q", got)
	}

	readExpired := env.call(t, http.MethodPost, pathReadEmail, []byte(`{"id":900}`))
	if code := errcode(t, readExpired); code != 2 {
		t.Fatalf("read_email expired errcode = %d (%v)", code, readExpired)
	}
	if got := errMessage(t, readExpired); got != "此邮件已过期，无法打开" {
		t.Fatalf("read_email expired errmsg = %q", got)
	}

	claimExpired := env.call(t, http.MethodPost, pathGetEmailReward, []byte(`{"id":900}`))
	if code := errcode(t, claimExpired); code != 2 {
		t.Fatalf("get_email_reward expired errcode = %d (%v)", code, claimExpired)
	}
	if got := errMessage(t, claimExpired); got != "此邮件已过期，无法领取" {
		t.Fatalf("get_email_reward expired errmsg = %q", got)
	}

	deleteExpired := env.call(t, http.MethodGet, pathDeleteEmail+"/900", nil)
	if code := errcode(t, deleteExpired); code != 2 {
		t.Fatalf("delete_email expired errcode = %d (%v)", code, deleteExpired)
	}
	if got := errMessage(t, deleteExpired); got != "此邮件已过期，无法删除" {
		t.Fatalf("delete_email expired errmsg = %q", got)
	}

	deleteNonNumeric := env.call(t, http.MethodGet, pathDeleteEmail+"/abc", nil)
	if code := errcode(t, deleteNonNumeric); code != 2 {
		t.Fatalf("delete_email non-numeric errcode = %d (%v)", code, deleteNonNumeric)
	}

	// 解不开的正文不能伪造成功。
	broken := env.call(t, http.MethodPost, pathReadEmail, []byte(`not json`))
	if code := errcode(t, broken); code != 1 {
		t.Fatalf("broken body errcode = %d (%v)", code, broken)
	}
	if got := errMessage(t, broken); got != "参数错误" {
		t.Fatalf("broken body errmsg = %q", got)
	}

	// 过期邮件不会被读信/领奖顺手标成已领取。
	stored, err := env.store.Mail(t.Context(), testAccount, testUserID, 900)
	if err != nil {
		t.Fatalf("store.Mail() error = %v", err)
	}
	if stored.IsGet != UngetAward || stored.IsRead != Unread {
		t.Fatalf("expired mail mutated: %+v", stored)
	}

	// 存档物品容器坏掉时，附件发不出去 → errcode 1，并且邮件保持可领，
	// 不能回一个“领取成功”的空应答。
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(`{"userid": 42, "items": {}}`),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	grantFailed := env.call(t, http.MethodPost, pathGetEmailReward, []byte(`{"id":1}`))
	if code := errcode(t, grantFailed); code != 1 {
		t.Fatalf("grant failure errcode = %d (%v)", code, grantFailed)
	}
	if got := errMessage(t, grantFailed); got != "附件发放失败" {
		t.Fatalf("grant failure errmsg = %q", got)
	}
	unclaimed, err := env.store.Mail(t.Context(), testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("store.Mail() error = %v", err)
	}
	if unclaimed.IsGet != UngetAward {
		t.Fatalf("mail marked claimed after grant failure: is_get = %d", unclaimed.IsGet)
	}
}

func TestRegisterOnlyWhenProtocolConfigured(t *testing.T) {
	mod := New(nil, nil, nil, nil, nil)
	if mod.Name() != "mailbox" {
		t.Fatalf("Name() = %q", mod.Name())
	}
	if mod.Migrations() == nil {
		t.Fatal("Migrations() = nil, want embedded schema")
	}
	patterns := mod.OfficialPatterns()
	if len(patterns) != 7 {
		t.Fatalf("OfficialPatterns() len = %d, want 7", len(patterns))
	}

	mux := http.NewServeMux()
	mod.Register(mux) // proto/依赖为空：不挂路由，也不 panic
	if _, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, pathGetEmailInfo, nil)); pattern != "" {
		t.Fatalf("unexpected route %q", pattern)
	}
}
