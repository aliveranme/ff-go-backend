package telemetry

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestTelemetryEndpointsReturnOK(t *testing.T) {
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(proto, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	for _, ep := range endpoints {
		t.Run(ep.path, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), ep.method, server.URL+ep.path, bytes.NewReader([]byte(`{"k":"v"}`)))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("uuid", "uuid-test")
			req.Header.Set("userid", "1")
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := resp.Body.Close(); err != nil {
					t.Errorf("closing response: %v", err)
				}
			}()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := proto.DecryptBusiness(raw)
			if err != nil {
				t.Fatalf("decrypting response: %v", err)
			}
			if !bytes.Contains(plain, []byte(`"errcode":0`)) {
				t.Fatalf("response = %s", plain)
			}
		})
	}
}
