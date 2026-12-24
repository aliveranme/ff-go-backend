package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParsePythonEndpointsIgnoresCommentsAndNestedBrackets(t *testing.T) {
	source := []byte(`# ENDPOINTS = ["commented_out"]
ENDPOINTS = [
    "plain",
    # map_shop note: [2]/[3]/[4]/[5] contains a closing bracket
    'after_comment',
    "quoted]value",
]`)
	got := parsePythonEndpoints(source)
	want := []string{"plain", "after_comment", "quoted]value"}
	if len(got) != len(want) {
		t.Fatalf("parsePythonEndpoints() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parsePythonEndpoints()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParsePythonScansBootStrings(t *testing.T) {
	dir := t.TempDir()
	api := filepath.Join(dir, "fz_api")
	if err := os.MkdirAll(api, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(api, "sample.py"), []byte(`ENDPOINTS = [
    'alpha',
    # [x] comment must not truncate
    'beta',
]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fz_boot_server.py"), []byte(`# "/api/v5/commented"
routes = ["/api/v5/boot_route", '/api/service/get_game_config']
`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := parsePython(dir)
	if err != nil {
		t.Fatalf("parsePython() error = %v", err)
	}
	for _, name := range []string{"alpha", "beta", "boot_route", "get_game_config"} {
		if _, ok := got[name]; !ok {
			t.Errorf("missing %q in %v", name, got)
		}
	}
	if _, ok := got["commented"]; ok {
		t.Fatalf("commented route was counted: %v", got["commented"])
	}
}

func TestParseGoPatternsSupportsProjectForms(t *testing.T) {
	source := []byte(`package sample

const (
	pathOne = "/api/v5/one"
	pathTwo = "/api/v5/two/{id}"
	pathFull = "GET /api/v5/full"
	pathMail = "/api/v5/delete_email"
	methodPost = "POST"
	methodHTTP = http.MethodGet
)

var _ = []route{
	{"GET /api/v5/literal", nil},
	{methodPost + " " + pathOne, nil},
	{"POST " + pathTwo, nil},
	{methodHTTP + " " + pathTwo, nil},
	{"GET " + pathMail + "/{id}", nil},
	{http.MethodGet, pathOne, nil},
	{http.MethodPost, "/api/v5/pair"},
	{pathFull, nil},
}

// GET /api/v5/commented
`)

	got := parseGoPatterns(source)
	want := []string{
		"GET /api/v5/literal",
		"GET /api/v5/full",
		"POST /api/v5/one",
		"POST /api/v5/two/{id}",
		"GET /api/v5/two/{id}",
		"GET /api/v5/delete_email/{id}",
		"GET /api/v5/one",
		"POST /api/v5/pair",
	}
	if len(got) != len(want) {
		t.Fatalf("parseGoPatterns() = %v, want %d patterns %v", got, len(want), want)
	}
	seen := make(map[string]bool, len(got))
	for _, pattern := range got {
		seen[pattern] = true
	}
	for _, pattern := range want {
		if !seen[pattern] {
			t.Errorf("missing pattern %q in %v", pattern, got)
		}
	}
	if seen["GET /api/v5/commented"] {
		t.Fatalf("commented route was counted: %v", got)
	}
	if seen["GET /api/v5/delete_email"] {
		t.Fatalf("nested concat produced a false base path: %v", got)
	}
}

func TestParseGoSkipsDocFilesAndNormalizesManualRoutes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "modules", "sample")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "doc.go"), []byte("package sample\n// GET /api/v5/doc_only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module.go"), []byte("package sample\nconst path = \"GET /api/v5/actual\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := parseGo(root)
	if err != nil {
		t.Fatalf("parseGo() error = %v", err)
	}
	if _, exists := got["doc_only"]; exists {
		t.Fatalf("doc.go route was counted: %v", got["doc_only"])
	}
	if _, exists := got["actual"]; !exists {
		t.Fatalf("constant route missing: %v", got)
	}
	if _, exists := got["POST "]; exists {
		t.Fatalf("manual method leaked into endpoint name: %v", got["POST "])
	}
	if len(got["upload_user_file_3"]) == 0 {
		t.Fatalf("manual save routes missing: %v", got)
	}
}

func TestCoverageByRouteDistinguishesPartialAndNameOnly(t *testing.T) {
	routes := []Route{
		{Method: "GET", Path: "/api/v5/full", Patterns: []string{"/api/v5/full"}},
		{Method: "POST", Path: "/api/v5/optional[/{id}]", Patterns: []string{"/api/v5/optional", "/api/v5/optional/{id}"}},
		{Method: "GET", Path: "/api/cron/same", Patterns: []string{"/api/cron/same"}},
		{Method: "GET", Path: "/api/v5/same", Patterns: []string{"/api/v5/same"}},
	}
	goRoutes := map[string][]string{
		"full":     {"GET /api/v5/full"},
		"optional": {"POST /api/v5/optional"},
		"same":     {"GET /api/v5/same"},
	}
	full, partial := coverageByRoute(routes, goRoutes)
	if full != 2 || partial != 1 {
		t.Fatalf("coverageByRoute() = full %d, partial %d; want 2, 1", full, partial)
	}
}
