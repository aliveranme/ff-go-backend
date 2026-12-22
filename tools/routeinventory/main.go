// Command routeinventory parses the official PHP backend routes and compares them
// with the single-player Python backend and this Go project.
package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Route struct {
	Method     string
	Path       string
	Patterns   []string
	Controller string
	Action     string
	Source     string
}

var (
	groupRE = regexp.MustCompile(`\$app->group\(\s*["']([^"']+)["']`)
	routeRE = regexp.MustCompile(`\$(this|app)->(get|post|put|delete|patch|any|map)\s*\(\s*["']([^"']+)["']\s*,\s*(?:["']([A-Za-z0-9_]+):([A-Za-z0-9_]+)["']|function)`)
	pyList  = regexp.MustCompile(`(?s)ENDPOINTS\s*=\s*\[(.*?)\]`)
	pyName  = regexp.MustCompile(`["']([A-Za-z0-9_]+)["']`)
	pyBoot  = regexp.MustCompile(`["'](/api/(?:v5|service(?:_android|_ios)?|cron|process)/[A-Za-z0-9_]+)`)
	goRoute = regexp.MustCompile(`HandleFunc\("([A-Z]+) ([^"]+)"`)
)

func main() {
	official := flag.String("official", "", "official PHP src directory")
	python := flag.String("python", "", "single-player Python jhserver directory")
	pythonEndpoints := flag.String("python-endpoints", "", "optional server_endpoints.txt")
	goRoot := flag.String("go-root", ".", "Go repository root")
	out := flag.String("out", "docs/compat", "output directory")
	goOut := flag.String("go-out", "internal/officialapi/routes_gen.go", "generated Go route table")
	flag.Parse()

	if *official == "" {
		fmt.Fprintln(os.Stderr, "missing -official")
		os.Exit(2)
	}

	routes, err := parseOfficial(*official)
	check(err)

	py := map[string][]string{}
	if *pythonEndpoints != "" {
		py, err = parseEndpointList(*pythonEndpoints)
		check(err)
	} else if *python != "" {
		py, err = parsePython(*python)
		check(err)
	}
	goRoutes, err := parseGo(*goRoot)
	check(err)

	check(os.MkdirAll(*out, 0o750))
	check(writeJSON(filepath.Join(*out, "official-routes.json"), routes))
	check(writeCSV(filepath.Join(*out, "endpoint-matrix.csv"), routes, py, goRoutes))
	check(writeMarkdown(filepath.Join(*out, "endpoint-matrix.md"), routes, py, goRoutes))
	check(writeGoTable(*goOut, routes))

	fmt.Printf("official routes=%d names=%d python=%d go=%d\n",
		len(routes), len(namesOfRoutes(routes)), len(py), len(goRoutes))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseOfficial(dir string) ([]Route, error) {
	var files []string
	for _, name := range []string{"routes.php", "service_routes.php", "cron_routes.php"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			files = append(files, name)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no route files under %s", dir)
	}

	seen := map[string]Route{}
	for _, name := range files {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
		prefix := ""
		for sc.Scan() {
			line := sc.Text()
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if m := groupRE.FindStringSubmatch(line); m != nil {
				prefix = m[1]
				continue
			}
			if strings.Contains(line, "})->add(") {
				prefix = ""
			}
			m := routeRE.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			full := prefix + m[3]
			if !strings.HasPrefix(m[3], "/") {
				full = prefix + "/" + m[3]
			}
			full = strings.ReplaceAll(full, "//", "/")
			method := strings.ToUpper(m[2])
			key := method + " " + full
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = Route{
				Method: method, Path: full, Patterns: expandOptional(normalizeSlimPattern(full)),
				Controller: m[4], Action: m[5], Source: name,
			}
		}
		if err := sc.Err(); err != nil {
			f.Close()
			return nil, err
		}
		f.Close()
	}

	routes := make([]Route, 0, len(seen))
	for _, r := range seen {
		routes = append(routes, r)
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path == routes[j].Path {
			return routes[i].Method < routes[j].Method
		}
		return routes[i].Path < routes[j].Path
	})
	return routes, nil
}

func parseEndpointList(path string) (map[string][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string][]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name := strings.TrimSpace(sc.Text())
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		out[name] = append(out[name], "server_endpoints")
	}
	return out, sc.Err()
}

func parsePython(dir string) (map[string][]string, error) {
	out := map[string][]string{}
	files, err := filepath.Glob(filepath.Join(dir, "fz_api", "*.py"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		m := pyList.FindSubmatch(data)
		if m == nil {
			continue
		}
		for _, n := range pyName.FindAllSubmatch(m[1], -1) {
			out[string(n[1])] = appendUnique(out[string(n[1])], strings.TrimSuffix(filepath.Base(file), ".py"))
		}
	}
	boot := filepath.Join(dir, "fz_boot_server.py")
	if data, err := os.ReadFile(boot); err == nil {
		for _, m := range pyBoot.FindAllSubmatch(data, -1) {
			name := endpointName(string(m[1]))
			out[name] = appendUnique(out[name], "boot")
		}
	}
	return out, nil
}

func parseGo(root string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, pattern := range []string{
		"POST /api/v5/upload_user_file_3", "POST /api/v5/upload_user_file_3/{flag}",
		"POST /api/v5/upload_user_file_3/{flag}/{cheat}",
		"POST /api/v5/upload_user_file_4", "POST /api/v5/upload_user_file_5",
	} {
		name := endpointName(pattern)
		out[name] = appendUnique(out[name], "manual"+pattern[len("POST "):])
	}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range goRoute.FindAllSubmatch(data, -1) {
			pattern := string(m[2])
			name := endpointName(pattern)
			out[name] = appendUnique(out[name], string(m[1])+" "+pattern)
		}
		return nil
	})
	return out, err
}

func namesOfRoutes(routes []Route) map[string]Route {
	out := map[string]Route{}
	for _, r := range routes {
		n := endpointName(r.Path)
		if existing, ok := out[n]; ok {
			existing.Method += "," + r.Method
			out[n] = existing
			continue
		}
		out[n] = r
	}
	return out
}

func endpointName(path string) string {
	path = strings.SplitN(path, "?", 2)[0]
	for _, prefix := range []string{
		"/api/v5/", "/api/service_android/", "/api/service_ios/", "/api/service/",
		"/api/cron/", "/api/process/", "/api/", "/v1/",
	} {
		if strings.HasPrefix(path, prefix) {
			path = strings.TrimPrefix(path, prefix)
			break
		}
	}
	path = strings.Trim(path, "/")
	if i := strings.IndexByte(path, '/'); i >= 0 {
		path = path[:i]
	}
	if i := strings.IndexByte(path, '['); i >= 0 {
		path = path[:i]
	}
	return path
}

var embeddedWildcard = regexp.MustCompile(`([^/])\{[^/{}]+\}`)

// normalizeSlimPattern 处理 Slim 里把占位符直接贴在段尾的写法
// （dl_notify{args}）；Go ServeMux 的通配符必须独占一段，这里退化为基路径。
func normalizeSlimPattern(s string) string {
	return embeddedWildcard.ReplaceAllString(s, "$1")
}

func expandOptional(s string) []string {
	i := strings.IndexByte(s, '[')
	if i < 0 {
		return []string{s}
	}
	depth := 0
	end := -1
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				end = j
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return []string{s}
	}
	base, inside, rest := s[:i], s[i+1:end], s[end+1:]
	var out []string
	for _, r := range expandOptional(rest) {
		out = append(out, base+r)
	}
	for _, in := range expandOptional(inside) {
		for _, r := range expandOptional(rest) {
			out = append(out, base+in+r)
		}
	}
	return uniqueStrings(out)
}

func writeJSON(path string, routes []Route) error {
	type doc struct {
		Count  int     `json:"count"`
		Routes []Route `json:"routes"`
	}
	data, err := json.MarshalIndent(doc{Count: len(routes), Routes: routes}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func writeCSV(path string, routes []Route, py, goRoutes map[string][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	_ = w.Write([]string{"endpoint", "methods", "official_paths", "controller", "action", "python", "go", "status"})
	names := allNames(routes, py, goRoutes)
	for _, name := range names {
		rs := routesForName(routes, name)
		methods := uniqueMethods(rs)
		paths := make([]string, 0, len(rs))
		controllers := map[string]struct{}{}
		actions := map[string]struct{}{}
		for _, r := range rs {
			paths = append(paths, r.Method+" "+r.Path)
			if r.Controller != "" {
				controllers[r.Controller] = struct{}{}
			}
			if r.Action != "" {
				actions[r.Action] = struct{}{}
			}
		}
		_ = w.Write([]string{
			name, strings.Join(methods, "|"), strings.Join(paths, "|"),
			strings.Join(keys(controllers), "|"), strings.Join(keys(actions), "|"),
			strings.Join(py[name], "|"), strings.Join(goRoutes[name], "|"),
			status(rs, py, goRoutes, name),
		})
	}
	return w.Error()
}

func writeMarkdown(path string, routes []Route, py, goRoutes map[string][]string) error {
	names := allNames(routes, py, goRoutes)
	officialNames := map[string]struct{}{}
	for _, r := range routes {
		officialNames[endpointName(r.Path)] = struct{}{}
	}
	officialOnly := 0
	both := 0
	goCovered := 0
	for _, name := range names {
		_, inOfficial := officialNames[name]
		if inOfficial && len(py[name]) == 0 {
			officialOnly++
		}
		if inOfficial && len(py[name]) > 0 {
			both++
		}
		if inOfficial && len(goRoutes[name]) > 0 {
			goCovered++
		}
	}

	var b strings.Builder
	b.WriteString("# 官方接口清单 · 单机 Python · Go 覆盖对比\n\n")
	fmt.Fprintf(&b, "- 官方唯一 method+path: **%d**\n", len(routes))
	fmt.Fprintf(&b, "- 官方端点名: **%d**\n", len(officialNames))
	fmt.Fprintf(&b, "- 单机 Python 端点名: **%d**\n", len(py))
	fmt.Fprintf(&b, "- Go 已注册端点名: **%d**\n\n", len(goRoutes))

	b.WriteString("| 指标 | 数量 |\n| --- | ---: |\n")
	fmt.Fprintf(&b, "| 官方端点 | %d |\n", len(officialNames))
	fmt.Fprintf(&b, "| 官方 + Python 均有 | %d |\n", both)
	fmt.Fprintf(&b, "| 官方有、Python 无 | %d |\n", officialOnly)
	fmt.Fprintf(&b, "| 官方有、Go 已注册 | %d |\n\n", goCovered)

	b.WriteString("## 官方有、单机 Python 无\n\n")
	for _, name := range names {
		_, inOfficial := officialNames[name]
		if inOfficial && len(py[name]) == 0 {
			fmt.Fprintf(&b, "- `%s`\n", name)
		}
	}
	b.WriteString("\n## 单机 Python 有、官方无\n\n")
	for _, name := range names {
		_, inOfficial := officialNames[name]
		if !inOfficial && len(py[name]) > 0 {
			fmt.Fprintf(&b, "- `%s`（%s）\n", name, strings.Join(py[name], ", "))
		}
	}
	b.WriteString("\n## Go 已注册端点\n\n")
	for _, name := range names {
		if len(goRoutes[name]) > 0 {
			fmt.Fprintf(&b, "- `%s`：%s\n", name, strings.Join(goRoutes[name], ", "))
		}
	}
	b.WriteString("\n完整逐条矩阵见 `endpoint-matrix.csv`，机器可读清单见 `official-routes.json`。\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeGoTable(path string, routes []Route) error {
	var b strings.Builder
	b.WriteString("// Code generated by tools/routeinventory; DO NOT EDIT.\n\n")
	b.WriteString("package officialapi\n\n")
	fmt.Fprintf(&b, "// ExpectedRouteCount 是当前官方路由登记数（method+path 去重后）。\nconst ExpectedRouteCount = %d\n\n", len(routes))
	b.WriteString("// Routes 是官方后台的全量路由表，按 path 排序。\n")
	b.WriteString("var Routes = []Route{\n")
	for _, r := range routes {
		fmt.Fprintf(&b, "\t{\n\t\tMethod: %q,\n\t\tPath: %q,\n\t\tPatterns: []string{%s},\n\t\tController: %q,\n\t\tAction: %q,\n\t\tSource: %q,\n\t},\n",
			r.Method, r.Path, quotedList(r.Patterns), r.Controller, r.Action, r.Source)
	}
	b.WriteString("}\n")

	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return fmt.Errorf("formatting generated routes: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, src, 0o644)
}

func allNames(routes []Route, py, goRoutes map[string][]string) []string {
	set := map[string]struct{}{}
	for _, r := range routes {
		set[endpointName(r.Path)] = struct{}{}
	}
	for k := range py {
		set[k] = struct{}{}
	}
	for k := range goRoutes {
		set[k] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func routesForName(routes []Route, name string) []Route {
	var out []Route
	for _, r := range routes {
		if endpointName(r.Path) == name {
			out = append(out, r)
		}
	}
	return out
}

func status(rs []Route, py, goRoutes map[string][]string, name string) string {
	var parts []string
	if len(rs) > 0 {
		parts = append(parts, "official")
	}
	if len(py[name]) > 0 {
		parts = append(parts, "python")
	}
	if len(goRoutes[name]) > 0 {
		parts = append(parts, "go")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "+")
}

func uniqueMethods(rs []Route) []string {
	set := map[string]struct{}{}
	for _, r := range rs {
		set[r.Method] = struct{}{}
	}
	return keys(set)
}

func keys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func quotedList(items []string) string {
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, fmt.Sprintf("%q", item))
	}
	return strings.Join(quoted, ", ")
}

func appendUnique(slice []string, value string) []string {
	for _, item := range slice {
		if item == value {
			return slice
		}
	}
	return append(slice, value)
}

func uniqueStrings(items []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}
