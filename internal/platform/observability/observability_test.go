package observability

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTraceparentPropagationAndGeneration(t *testing.T) {
	recorder := New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		trace, ok := TraceFromContext(r.Context())
		if !ok || trace.TraceID == "" || trace.SpanID == "" {
			t.Errorf("trace missing from context: %+v", trace)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewServer(recorder.Wrap(mux))
	defer server.Close()

	incoming := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	req, _ := http.NewRequest("GET", server.URL+"/ping", nil)
	req.Header.Set("traceparent", incoming)
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	out := resp.Header.Get("traceparent")
	parts := strings.Split(out, "-")
	if len(parts) != 4 || parts[1] != "4bf92f3577b34da6a3ce929d0e0e4736" || parts[2] == "00f067aa0ba902b7" {
		t.Fatalf("traceparent = %q, want continued trace with a new span", out)
	}
	if got := resp.Header.Get("X-Trace-Id"); got != parts[1] {
		t.Fatalf("X-Trace-Id = %q, want %q", got, parts[1])
	}

	req, _ = http.NewRequest("GET", server.URL+"/ping", nil)
	req.Header.Set("traceparent", "not-a-traceparent")
	resp, err = server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	generated := strings.Split(resp.Header.Get("traceparent"), "-")
	if len(generated) != 4 || len(generated[1]) != 32 || len(generated[2]) != 16 {
		t.Fatalf("generated traceparent invalid: %q", resp.Header.Get("traceparent"))
	}
}

func TestMetricsAndSlowRequest(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	recorder := New(log, time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(3 * time.Millisecond)
		w.WriteHeader(http.StatusTeapot)
	})
	server := httptest.NewServer(recorder.Wrap(mux))
	defer server.Close()

	for range 2 {
		resp, err := server.Client().Get(server.URL + "/slow")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}

	scrape := recorder.exposition()
	for _, want := range []string{
		"ff_http_requests_in_flight 0",
		"ff_http_requests_total{method=\"GET\",route=\"GET /slow\",status=\"418\"} 2",
		"ff_http_request_duration_seconds_count{method=\"GET\",route=\"GET /slow\"} 2",
		"ff_http_slow_requests_total{method=\"GET\",route=\"GET /slow\"} 2",
		"ff_process_uptime_seconds",
	} {
		if !strings.Contains(scrape, want) {
			t.Errorf("metrics missing %q:\n%s", want, scrape)
		}
	}

	entries := strings.Split(strings.TrimSpace(logs.String()), "\n")
	var sawSpan, sawSlow bool
	for _, entry := range entries {
		var record map[string]any
		if err := json.Unmarshal([]byte(entry), &record); err != nil {
			t.Fatalf("log line is not JSON: %q", entry)
		}
		switch record["msg"] {
		case "http span":
			sawSpan = sawSpan || record["trace_id"] != "" && record["span_id"] != ""
		case "slow request":
			sawSlow = true
		}
	}
	if !sawSpan {
		t.Error("missing http span log with trace_id/span_id")
	}
	if !sawSlow {
		t.Error("missing slow request warning")
	}
}

func TestMetricsHandler(t *testing.T) {
	recorder := New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", recorder.Metrics())
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	server := httptest.NewServer(recorder.Wrap(mux))
	defer server.Close()

	resp, err := server.Client().Get(server.URL + "/ok")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	resp, err = server.Client().Get(server.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type = %q", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `route="GET /ok"`) {
		t.Fatalf("metrics missing /ok route:\n%s", body)
	}
}
