package recycle

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestRecycleInfoAndExchange(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	doc := []byte(`[{"lv":10,"items":[{"itemId":"25maskitem01","count":2}]}]`)
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{AccountID: "acc", UserID: 1, SlotIndex: 1, Document: doc}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	proto, err := protocol.New(protocol.Config{Key: bytes.Repeat([]byte{'k'}, 32), IV: bytes.Repeat([]byte{'i'}, 16)})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(roles, proto, dataver.New(1), log).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	call := func(path string, body any) map[string]any {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			encrypted, err := proto.BusinessBytes(raw)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(encrypted)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("uuid", "acc")
		req.Header.Set("userid", "1")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := proto.DecryptBusiness(out)
		if err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(plain, &decoded); err != nil {
			t.Fatalf("decode: %v (%s)", err, plain)
		}
		return decoded
	}

	info := call("/api/v5/get_recycle_activity_info", nil)
	if info["errcode"].(float64) != 0 {
		t.Fatalf("info errcode = %v", info["errcode"])
	}
	exchange := call("/api/v5/recycle_items", map[string]any{"rid": 1, "num": 1})
	if exchange["errcode"].(float64) != 0 {
		t.Fatalf("recycle errcode = %v msg=%v", exchange["errcode"], exchange["errmsg"])
	}
	role, err := roles.Load(t.Context(), "acc", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := role.Currency("zongheng"); got != 2 {
		t.Fatalf("zongheng = %d, want 2", got)
	}
	if got := role.ItemCount("25maskitem01"); got != 1 {
		t.Fatalf("mask count = %d, want 1", got)
	}
	again := call("/api/v5/recycle_items", map[string]any{"rid": 1, "num": 1})
	if again["errcode"].(float64) != 0 {
		t.Fatalf("second recycle errcode = %v", again["errcode"])
	}
	role, err = roles.Load(t.Context(), "acc", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := role.ItemCount("25maskitem01"); got != 0 {
		t.Fatalf("mask count = %d, want 0", got)
	}
}
