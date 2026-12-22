package advertise

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func newTestModule(t *testing.T) (*Module, *sql.DB, *httptest.Server) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "advertise.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mod := New(db, nil)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return mod, db, server
}

func decode(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decoding %q: %v", raw, err)
	}
	return out
}

func TestRecordNotify(t *testing.T) {
	_, db, server := newTestModule(t)

	resp, err := server.Client().Get(server.URL + "/api/service_android/record_notify")
	if err != nil {
		t.Fatalf("GET record_notify: %v", err)
	}
	body := decode(t, resp)
	if ok, _ := body["res"].(bool); ok {
		t.Fatalf("missing clickid accepted: %v", body)
	}

	query := url.Values{"clickid": {"click-123"}, "ip": {"127.0.0.1"}, "pkg": {"fzjh"}}
	resp, err = server.Client().Get(server.URL + "/api/service_android/record_notify?" + query.Encode())
	if err != nil {
		t.Fatalf("GET record_notify: %v", err)
	}
	body = decode(t, resp)
	if code, _ := body["code"].(float64); int(code) != 200 {
		t.Fatalf("record_notify = %v", body)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM advertise_events WHERE kind = 'notify' AND clickid = 'click-123'`).Scan(&count); err != nil {
		t.Fatalf("query events: %v", err)
	}
	if count != 1 {
		t.Fatalf("notify rows = %d, want 1", count)
	}
}

func TestReportAdsInfo(t *testing.T) {
	_, db, server := newTestModule(t)

	post := func(payload string) map[string]any {
		resp, err := server.Client().Post(server.URL+"/api/service_android/report_ads_info", "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("POST report_ads_info: %v", err)
		}
		return decode(t, resp)
	}

	if body := post(`{"adid":"a1"}`); int(body["errcode"].(float64)) != -1 {
		t.Fatalf("missing status accepted: %v", body)
	}
	if body := post(`not-json`); int(body["errcode"].(float64)) != -1 {
		t.Fatalf("invalid json accepted: %v", body)
	}

	body := post(`{"adid":"a1","status":1,"errcode":0,"errmsg":"OK","extra":"x","text":"done"}`)
	if code, _ := body["errcode"].(float64); int(code) != 0 {
		t.Fatalf("report_ads_info = %v", body)
	}

	var adID, status, other string
	if err := db.QueryRow(`SELECT adid, CAST(status AS TEXT), other FROM advertise_events WHERE kind = 'report'`).Scan(&adID, &status, &other); err != nil {
		t.Fatalf("query report: %v", err)
	}
	if adID != "a1" || status != "1" || other != "done" {
		t.Fatalf("report row = %q/%q/%q", adID, status, other)
	}
}

func TestReportTruncatesLongText(t *testing.T) {
	_, db, server := newTestModule(t)
	long := strings.Repeat("x", maxTextField+100)
	payload, _ := json.Marshal(map[string]any{"adid": "a1", "status": 2, "text": long})
	resp, err := server.Client().Post(server.URL+"/api/service_android/report_ads_info", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("POST report_ads_info: %v", err)
	}
	if body := decode(t, resp); int(body["errcode"].(float64)) != 0 {
		t.Fatalf("report_ads_info = %v", body)
	}
	var length int
	if err := db.QueryRow(`SELECT LENGTH(other) FROM advertise_events WHERE kind = 'report'`).Scan(&length); err != nil {
		t.Fatalf("query report length: %v", err)
	}
	if length != maxTextField {
		t.Fatalf("other length = %d, want %d", length, maxTextField)
	}
}
