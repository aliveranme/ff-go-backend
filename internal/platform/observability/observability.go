// Package observability provides dependency-free HTTP metrics, W3C trace
// propagation and slow-request logging for the local server.
package observability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// defaultBuckets are the Prometheus default histogram buckets (seconds).
var defaultBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type traceKey struct{}

// Trace is the server span attached to a request context.
type Trace struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
}

// TraceFromContext returns the server span, when the middleware ran.
func TraceFromContext(ctx context.Context) (Trace, bool) {
	trace, ok := ctx.Value(traceKey{}).(Trace)
	return trace, ok
}

type routeKey struct {
	Method string
	Route  string
}

type statusKey struct {
	Method string
	Route  string
	Status int
}

type histogram struct {
	Buckets []float64
	Counts  []uint64
	Sum     float64
	Count   uint64
}

func newHistogram() *histogram {
	return &histogram{
		Buckets: defaultBuckets,
		Counts:  make([]uint64, len(defaultBuckets)),
	}
}

func (h *histogram) observe(seconds float64) {
	h.Count++
	h.Sum += seconds
	for i, bound := range h.Buckets {
		if seconds <= bound {
			h.Counts[i]++
		}
	}
}

// Recorder collects request metrics and logs spans/slow requests.
type Recorder struct {
	log           *slog.Logger
	slowThreshold time.Duration
	started       time.Time

	inFlight atomic.Int64

	mu          sync.Mutex
	requests    map[statusKey]uint64
	durations   map[routeKey]*histogram
	slow        map[routeKey]uint64
	traceCounts map[string]uint64
}

// New builds a Recorder. A zero slowThreshold disables slow-request warnings.
func New(log *slog.Logger, slowThreshold time.Duration) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	return &Recorder{
		log:           log,
		slowThreshold: slowThreshold,
		started:       time.Now(),
		requests:      make(map[statusKey]uint64),
		durations:     make(map[routeKey]*histogram),
		slow:          make(map[routeKey]uint64),
		traceCounts:   make(map[string]uint64),
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Wrap records metrics and a server span for each request. Incoming W3C
// traceparent is continued; otherwise a new trace is started.
func (r *Recorder) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		r.inFlight.Add(1)
		defer r.inFlight.Add(-1)

		trace := startSpan(req.Header.Get("traceparent"))
		w.Header().Set("traceparent", formatTraceparent(trace))
		w.Header().Set("X-Trace-Id", trace.TraceID)
		req = req.WithContext(context.WithValue(req.Context(), traceKey{}, trace))

		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, req)

		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		duration := time.Since(start)
		route := routeOf(req)
		r.observe(req.Method, route, rec.status, duration)

		r.log.InfoContext(req.Context(), "http span",
			"trace_id", trace.TraceID,
			"span_id", trace.SpanID,
			"parent_span_id", trace.ParentSpanID,
			"method", req.Method,
			"route", route,
			"path", req.URL.Path,
			"status", rec.status,
			"duration_ms", float64(duration.Microseconds())/1000,
		)
		if r.slowThreshold > 0 && duration >= r.slowThreshold {
			r.log.WarnContext(req.Context(), "slow request",
				"trace_id", trace.TraceID,
				"span_id", trace.SpanID,
				"method", req.Method,
				"route", route,
				"path", req.URL.Path,
				"status", rec.status,
				"duration_ms", float64(duration.Microseconds())/1000,
				"threshold", r.slowThreshold.String(),
			)
		}
	})
}

func (r *Recorder) observe(method, route string, status int, duration time.Duration) {
	seconds := duration.Seconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests[statusKey{Method: method, Route: route, Status: status}]++
	if r.slowThreshold > 0 && duration >= r.slowThreshold {
		r.slow[routeKey{Method: method, Route: route}]++
	}
	key := routeKey{Method: method, Route: route}
	hist, ok := r.durations[key]
	if !ok {
		hist = newHistogram()
		r.durations[key] = hist
	}
	hist.observe(seconds)
}

func routeOf(req *http.Request) string {
	if req.Pattern != "" {
		return req.Pattern
	}
	return "unmatched"
}

// Metrics serves the Prometheus text exposition format.
func (r *Recorder) Metrics() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(r.exposition()))
	})
}

func (r *Recorder) exposition() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out strings.Builder
	writeHelp(&out, "ff_http_requests_in_flight", "gauge", "Current number of in-flight HTTP requests.")
	fmt.Fprintf(&out, "ff_http_requests_in_flight %d\n", r.inFlight.Load())

	writeHelp(&out, "ff_process_uptime_seconds", "gauge", "Seconds since the process started serving.")
	fmt.Fprintf(&out, "ff_process_uptime_seconds %s\n", strconv.FormatFloat(time.Since(r.started).Seconds(), 'f', 3, 64))

	statusKeys := make([]statusKey, 0, len(r.requests))
	for key := range r.requests {
		statusKeys = append(statusKeys, key)
	}
	sort.Slice(statusKeys, func(i, j int) bool { return statusKeyLess(statusKeys[i], statusKeys[j]) })
	writeHelp(&out, "ff_http_requests_total", "counter", "Total HTTP requests by method, route pattern and status.")
	for _, key := range statusKeys {
		fmt.Fprintf(&out, "ff_http_requests_total{method=\"%s\",route=\"%s\",status=\"%s\"} %d\n",
			escapeLabel(key.Method), escapeLabel(key.Route), strconv.Itoa(key.Status), r.requests[key])
	}

	routeKeys := make([]routeKey, 0, len(r.durations))
	for key := range r.durations {
		routeKeys = append(routeKeys, key)
	}
	sort.Slice(routeKeys, func(i, j int) bool { return routeKeyLess(routeKeys[i], routeKeys[j]) })
	writeHelp(&out, "ff_http_request_duration_seconds", "histogram", "HTTP request duration in seconds by method and route pattern.")
	for _, key := range routeKeys {
		hist := r.durations[key]
		labels := fmt.Sprintf("method=\"%s\",route=\"%s\"", escapeLabel(key.Method), escapeLabel(key.Route))
		for i, bound := range hist.Buckets {
			fmt.Fprintf(&out, "ff_http_request_duration_seconds_bucket{%s,le=%q} %d\n", labels, strconv.FormatFloat(bound, 'g', -1, 64), hist.Counts[i])
		}
		fmt.Fprintf(&out, "ff_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", labels, hist.Count)
		fmt.Fprintf(&out, "ff_http_request_duration_seconds_sum{%s} %s\n", labels, strconv.FormatFloat(hist.Sum, 'g', -1, 64))
		fmt.Fprintf(&out, "ff_http_request_duration_seconds_count{%s} %d\n", labels, hist.Count)
	}

	writeHelp(&out, "ff_http_slow_requests_total", "counter", "HTTP requests at or above the slow-request threshold.")
	slowKeys := make([]routeKey, 0, len(r.slow))
	for key := range r.slow {
		slowKeys = append(slowKeys, key)
	}
	sort.Slice(slowKeys, func(i, j int) bool { return routeKeyLess(slowKeys[i], slowKeys[j]) })
	for _, key := range slowKeys {
		fmt.Fprintf(&out, "ff_http_slow_requests_total{method=\"%s\",route=\"%s\"} %d\n",
			escapeLabel(key.Method), escapeLabel(key.Route), r.slow[key])
	}
	return out.String()
}

func writeHelp(out *strings.Builder, name, kind, help string) {
	fmt.Fprintf(out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
}

func escapeLabel(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func statusKeyLess(a, b statusKey) bool {
	if a.Method != b.Method {
		return a.Method < b.Method
	}
	if a.Route != b.Route {
		return a.Route < b.Route
	}
	return a.Status < b.Status
}

func routeKeyLess(a, b routeKey) bool {
	if a.Method != b.Method {
		return a.Method < b.Method
	}
	return a.Route < b.Route
}

// startSpan continues a valid W3C traceparent or starts a new trace.
func startSpan(traceparent string) Trace {
	if traceID, parentID, ok := parseTraceparent(traceparent); ok {
		return Trace{TraceID: traceID, SpanID: randomHex(8), ParentSpanID: parentID}
	}
	return Trace{TraceID: randomHex(16), SpanID: randomHex(8)}
}

func parseTraceparent(value string) (traceID, spanID string, ok bool) {
	parts := strings.Split(strings.TrimSpace(value), "-")
	if len(parts) != 4 {
		return "", "", false
	}
	if len(parts[0]) != 2 || !isLowerHex(parts[0]) {
		return "", "", false
	}
	if len(parts[1]) != 32 || len(parts[2]) != 16 || len(parts[3]) != 2 {
		return "", "", false
	}
	if !isLowerHex(parts[1]) || !isLowerHex(parts[2]) || !isLowerHex(parts[3]) {
		return "", "", false
	}
	if strings.Trim(parts[1], "0") == "" || strings.Trim(parts[2], "0") == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func formatTraceparent(trace Trace) string {
	return "00-" + trace.TraceID + "-" + trace.SpanID + "-01"
}

func isLowerHex(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure is unrecoverable for tracing; fall back to time.
		now := time.Now().UnixNano()
		for i := range buf {
			buf[i] = byte(now >> (uint(i) % 8 * 8))
		}
	}
	for i := range buf {
		if i == 0 && buf[i] == 0 {
			buf[i] = 1
		}
	}
	return hex.EncodeToString(buf)
}
