// Command routeinventory parses the official PHP backend routes and compares them
// with the single-player Python backend and this Go project.
package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	pyRoute = regexp.MustCompile(`/api/(?:v5|service(?:_android|_ios)?|cron|process)/[A-Za-z0-9_]+`)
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
		module := strings.TrimSuffix(filepath.Base(file), ".py")
		for _, name := range parsePythonEndpoints(data) {
			out[name] = appendUnique(out[name], module)
		}
	}
	boot := filepath.Join(dir, "fz_boot_server.py")
	if data, err := os.ReadFile(boot); err == nil {
		for _, literal := range scanPythonStrings(data) {
			for _, match := range pyRoute.FindAllString(literal, -1) {
				name := endpointName(match)
				out[name] = appendUnique(out[name], "boot")
			}
		}
	}
	return out, nil
}

// parsePythonEndpoints extracts string literals from ENDPOINTS = [...] assignments
// while ignoring Python comments and string contents. A naive regex truncates at
// the first "]" in a comment (for example map_shop.py's "[2]/[3]" notes).
func parsePythonEndpoints(data []byte) []string {
	var out []string
	for i := 0; i < len(data); {
		switch {
		case data[i] == '#':
			i = skipPythonLine(data, i)
		case data[i] == '\'' || data[i] == '"':
			_, i = readPythonString(data, i)
		case isPythonIdentStart(data[i]):
			start := i
			i++
			for i < len(data) && isPythonIdentPart(data[i]) {
				i++
			}
			if string(data[start:i]) != "ENDPOINTS" {
				continue
			}
			i = skipPythonSpace(data, i)
			if i >= len(data) || data[i] != '=' {
				continue
			}
			i = skipPythonSpace(data, i+1)
			if i >= len(data) || data[i] != '[' {
				continue
			}
			var values []string
			values, i = readPythonList(data, i)
			out = append(out, values...)
		default:
			i++
		}
	}
	return out
}

// scanPythonStrings returns all string literals outside comments, retaining the
// contents for route extraction from fz_boot_server.py.
func scanPythonStrings(data []byte) []string {
	var out []string
	for i := 0; i < len(data); {
		switch {
		case data[i] == '#':
			i = skipPythonLine(data, i)
		case data[i] == '\'' || data[i] == '"':
			var value string
			value, i = readPythonString(data, i)
			out = append(out, value)
		default:
			i++
		}
	}
	return out
}

func readPythonList(data []byte, i int) ([]string, int) {
	var out []string
	depth := 0
	for i < len(data) {
		switch data[i] {
		case '#':
			i = skipPythonLine(data, i)
		case '\'', '"':
			var value string
			value, i = readPythonString(data, i)
			if depth == 1 {
				out = append(out, value)
			}
		case '[':
			depth++
			i++
		case ']':
			depth--
			i++
			if depth == 0 {
				return out, i
			}
		default:
			i++
		}
	}
	return out, i
}

func readPythonString(data []byte, i int) (string, int) {
	quote := data[i]
	delim := 1
	if i+2 < len(data) && data[i+1] == quote && data[i+2] == quote {
		delim = 3
	}
	start := i + delim
	i = start
	for i < len(data) {
		if data[i] == '\\' {
			i += 2
			continue
		}
		if delim == 3 {
			if i+2 < len(data) && data[i] == quote && data[i+1] == quote && data[i+2] == quote {
				return string(data[start:i]), i + 3
			}
		} else if data[i] == quote {
			return string(data[start:i]), i + 1
		} else if data[i] == '\n' {
			return string(data[start:i]), i
		}
		i++
	}
	return string(data[start:]), len(data)
}

func skipPythonLine(data []byte, i int) int {
	for i < len(data) && data[i] != '\n' {
		i++
	}
	return i
}

func skipPythonSpace(data []byte, i int) int {
	for i < len(data) {
		switch data[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '#':
			i = skipPythonLine(data, i)
		default:
			return i
		}
	}
	return i
}

func isPythonIdentStart(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isPythonIdentPart(b byte) bool {
	return isPythonIdentStart(b) || (b >= '0' && b <= '9')
}

func parseGo(root string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, kind := range []string{"3", "4", "5"} {
		base := "/api/v5/upload_user_file_" + kind
		for _, suffix := range []string{"", "/{flag}", "/{flag}/{cheat}"} {
			pattern := "POST " + base + suffix
			name := endpointName(base + suffix)
			out[name] = appendUnique(out[name], pattern)
		}
	}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || d.Name() == "doc.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, pattern := range parseGoPatterns(data) {
			_, path, _ := strings.Cut(pattern, " ")
			name := endpointName(path)
			out[name] = appendUnique(out[name], pattern)
		}
		return nil
	})
	return out, err
}

// parseGoPatterns 用 Go AST 求值项目现有的路由写法：完整字面量、常量、
// 任意长度的 + 拼接，以及 http.Method* 与 path 组成的 route 列表。注释不属于
// AST 表达式，不会被误计为路由。
func parseGoPatterns(data []byte) []string {
	file, err := parser.ParseFile(token.NewFileSet(), "routes.go", data, 0)
	if err != nil {
		return nil
	}

	constants := map[string]string{}
	for range 4 {
		for _, declaration := range file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range general.Specs {
				values, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range values.Names {
					if i >= len(values.Values) {
						continue
					}
					if value, ok := evalGoString(values.Values[i], constants); ok {
						constants[name.Name] = value
					}
				}
			}
		}
	}

	var out []string
	add := func(value string) {
		method, path, ok := strings.Cut(value, " ")
		if !ok || !isHTTPMethod(method) || !strings.HasPrefix(path, "/") {
			return
		}
		out = appendUnique(out, value)
	}
	for _, value := range constants {
		add(value)
	}

	stack := make([]ast.Node, 0, 32)
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, node)
		switch typed := node.(type) {
		case *ast.BasicLit:
			if typed.Kind == token.STRING {
				if value, err := strconv.Unquote(typed.Value); err == nil {
					add(value)
				}
			}
		case *ast.BinaryExpr:
			if typed.Op != token.ADD || nestedStringConcat(stack) {
				return true
			}
			if value, ok := evalGoString(typed, constants); ok {
				add(value)
			}
		case *ast.CompositeLit:
			if len(typed.Elts) < 2 {
				return true
			}
			first, firstOK := evalGoString(typed.Elts[0], constants)
			if !firstOK {
				return true
			}
			second, secondOK := evalGoString(typed.Elts[1], constants)
			switch {
			case secondOK && isHTTPMethod(first) && strings.HasPrefix(second, "/"):
				add(first + " " + second)
			default:
				add(first)
			}
		}
		return true
	})
	sort.Strings(out)
	return out
}

func nestedStringConcat(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	parent, ok := stack[len(stack)-2].(*ast.BinaryExpr)
	return ok && parent.Op == token.ADD
}

func evalGoString(expr ast.Expr, constants map[string]string) (string, bool) {
	switch typed := expr.(type) {
	case *ast.BasicLit:
		if typed.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(typed.Value)
		return value, err == nil
	case *ast.Ident:
		value, ok := constants[typed.Name]
		return value, ok
	case *ast.ParenExpr:
		return evalGoString(typed.X, constants)
	case *ast.BinaryExpr:
		if typed.Op != token.ADD {
			return "", false
		}
		left, leftOK := evalGoString(typed.X, constants)
		right, rightOK := evalGoString(typed.Y, constants)
		return left + right, leftOK && rightOK
	case *ast.SelectorExpr:
		pkg, ok := typed.X.(*ast.Ident)
		if !ok || pkg.Name != "http" || !strings.HasPrefix(typed.Sel.Name, "Method") {
			return "", false
		}
		method := strings.ToUpper(strings.TrimPrefix(typed.Sel.Name, "Method"))
		return method, isHTTPMethod(method)
	default:
		return "", false
	}
}

func isHTTPMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "DELETE", "PATCH":
		return true
	default:
		return false
	}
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

func coverageByRoute(routes []Route, goRoutes map[string][]string) (full, partial int) {
	patterns := map[string]struct{}{}
	for _, values := range goRoutes {
		for _, value := range values {
			method, path, ok := strings.Cut(value, " ")
			if !ok || !isHTTPMethod(method) || !strings.HasPrefix(path, "/") {
				continue
			}
			patterns[value] = struct{}{}
		}
	}
	for _, route := range routes {
		if len(route.Patterns) == 0 {
			continue
		}
		hits := 0
		for _, pattern := range route.Patterns {
			if _, ok := patterns[route.Method+" "+pattern]; ok {
				hits++
			}
		}
		switch {
		case hits == len(route.Patterns):
			full++
		case hits > 0:
			partial++
		}
	}
	return full, partial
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
	fullCoverage, partialCoverage := coverageByRoute(routes, goRoutes)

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
	fmt.Fprintf(&b, "| 官方端点名有 Go 记录 | %d |\n", goCovered)
	fmt.Fprintf(&b, "| 官方 method+path 完整覆盖 | %d |\n", fullCoverage)
	fmt.Fprintf(&b, "| 官方 method+path 部分覆盖 | %d |\n\n", partialCoverage)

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
