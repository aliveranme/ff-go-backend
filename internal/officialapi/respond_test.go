package officialapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestDecodeRejectsPlaintextByDefaultAndAllowsWithDevFlag(t *testing.T) {
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := NewResponder(proto, slog.New(slog.NewTextHandler(io.Discard, nil)))
	makeReq := func() *http.Request {
		return httptest.NewRequest(http.MethodPost, "/api/v5/test", bytes.NewReader([]byte(`{"a":1}`)))
	}
	if _, err := resp.Decode(makeReq()); err == nil {
		t.Fatal("plaintext JSON must be rejected when dev fallback is off")
	}
	t.Setenv("FF_DEV_PLAINTEXT_BODY", "1")
	plain, err := resp.Decode(makeReq())
	if err != nil || string(plain) != `{"a":1}` {
		t.Fatalf("dev plaintext fallback = %q, %v", plain, err)
	}
}
