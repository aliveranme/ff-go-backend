package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

//go:embed recipes.json
var recipeData []byte

//go:embed gaps.json
var gapData []byte

type sourceGap struct {
	Reason  string `json:"reason"`
	Missing string `json:"missing"`
	Origin  string `json:"origin"`
	Status  string `json:"status"`
}

func parseGaps() (map[string]sourceGap, error) {
	var gaps map[string]sourceGap
	if err := json.Unmarshal(gapData, &gaps); err != nil {
		return nil, fmt.Errorf("decoding embedded source gaps: %w", err)
	}
	for path, gap := range gaps {
		if path == "" || gap.Reason == "" || gap.Missing == "" || gap.Origin == "" || gap.Status == "" {
			return nil, fmt.Errorf("source gap %q needs reason, missing, origin and status", path)
		}
		switch gap.Status {
		case "official_restore", "project_extension", "static_gap":
		default:
			return nil, fmt.Errorf("source gap %q has invalid status %q", path, gap.Status)
		}
	}
	return gaps, nil
}

type recipe struct {
	Source string             `json:"source"`
	Table  []string           `json:"table"`
	Rows   string             `json:"rows"`
	Keys   []string           `json:"keys,omitempty"`
	Wrap   string             `json:"wrap,omitempty"`
	Fields map[string]fieldOp `json:"fields"`
	Order  []string           `json:"-"`
}

type fieldOp struct {
	From      string          `json:"from,omitempty"`
	Trunc     int             `json:"trunc,omitempty"`
	Const     json.RawMessage `json:"const,omitempty"`
	OmitEmpty bool            `json:"omitEmpty,omitempty"`
	As        string          `json:"as,omitempty"`
	Key       bool            `json:"key,omitempty"`
	Default   json.RawMessage `json:"default,omitempty"`
	EmptyAs   json.RawMessage `json:"emptyAs,omitempty"`
}

type recipeFile struct {
	Recipes  map[string]recipe `json:"recipes"`
	Coverage struct {
		Generated int `json:"generated"`
		Pending   int `json:"pending"`
	} `json:"-"`
}

func parseRecipes() (map[string]recipe, error) {
	var recipes map[string]recipe
	if err := json.Unmarshal(recipeData, &recipes); err != nil {
		return nil, fmt.Errorf("decoding embedded recipes: %w", err)
	}
	// encoding/json does not preserve object key order, so keep field order from
	// the snapshot files themselves: the recipe file is emitted in output order,
	// decoded here by scanning the raw JSON keys per recipe.
	orders, err := recipeFieldOrders(recipeData)
	if err != nil {
		return nil, err
	}
	for path, rc := range recipes {
		order := orders[path]
		if len(order) == 0 {
			for name := range rc.Fields {
				order = append(order, name)
			}
			sort.Strings(order)
		}
		rc.Order = order
		recipes[path] = rc
	}
	return recipes, nil
}

func recipeFieldOrders(raw []byte) (map[string][]string, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for path, message := range top {
		var holder struct {
			Fields json.RawMessage `json:"fields"`
		}
		if err := json.Unmarshal(message, &holder); err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(holder.Fields))
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		if delim, ok := token.(json.Delim); !ok || delim != '{' {
			return nil, fmt.Errorf("recipe %s: fields must be an object", path)
		}
		var order []string
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			order = append(order, key.(string))
			var skip json.RawMessage
			if err := decoder.Decode(&skip); err != nil {
				return nil, err
			}
		}
		out[path] = order
	}
	return out, nil
}

type orderedFields struct {
	keys   []string
	values map[string]any
}

func (o orderedFields) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buf.Write(encodedKey)
		buf.WriteByte(':')
		encodedValue, err := json.Marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		buf.Write(encodedValue)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func generateSnapshots(files map[string][]byte) (map[string][]byte, error) {
	recipes, err := parseRecipes()
	if err != nil {
		return nil, err
	}
	loader := &luaLoader{files: files, cache: map[string]any{}, loading: map[string]bool{}}
	decoded := map[string]any{}
	generated := make(map[string][]byte, len(recipes)+len(customGenerators))
	for assetPath, fn := range customGenerators {
		value, err := fn(files, loader)
		if err != nil {
			return nil, fmt.Errorf("generator %s: %w", assetPath, err)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encoding %s: %w", assetPath, err)
		}
		generated[assetPath] = raw
	}
	for assetPath, rc := range recipes {
		root, err := loadRecipeSource(files, loader, rc.Source, decoded)
		if err != nil {
			return nil, fmt.Errorf("recipe %s: %w", assetPath, err)
		}
		table, err := walkTable(root, rc.Table)
		if err != nil {
			return nil, fmt.Errorf("recipe %s: %w", assetPath, err)
		}
		value, err := projectTable(table, rc)
		if err != nil {
			return nil, fmt.Errorf("recipe %s: %w", assetPath, err)
		}
		if rc.Wrap != "" {
			value = map[string]any{rc.Wrap: value}
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encoding %s: %w", assetPath, err)
		}
		generated[assetPath] = raw
	}
	return generated, nil
}

func loadRecipeSource(files map[string][]byte, loader *luaLoader, source string, cache map[string]any) (any, error) {
	if value, ok := cache[source]; ok {
		return value, nil
	}
	var (
		value any
		err   error
	)
	switch {
	case strings.HasSuffix(strings.ToLower(source), ".lua"):
		value, err = loader.parse(source)
	default:
		raw, ok := files["backend/"+source]
		if !ok {
			return nil, fmt.Errorf("missing backend source %q", source)
		}
		err = json.Unmarshal(raw, &value)
	}
	if err != nil {
		return nil, err
	}
	cache[source] = value
	return value, nil
}

func walkTable(root any, path []string) (any, error) {
	current := root
	for _, part := range path {
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[part]
			if !ok {
				return nil, fmt.Errorf("table path %q: missing key %q", strings.Join(path, "."), part)
			}
			current = next
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, fmt.Errorf("table path %q: invalid index %q", strings.Join(path, "."), part)
			}
			current = typed[index]
		default:
			return nil, fmt.Errorf("table path %q: cannot descend into %T", strings.Join(path, "."), current)
		}
	}
	return current, nil
}

func projectTable(table any, rc recipe) (any, error) {
	switch rc.Rows {
	case "map":
		rows, ok := table.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rows=map requires an object table, got %T", table)
		}
		keys := rc.Keys
		if len(keys) == 0 {
			keys = make([]string, 0, len(rows))
			for key := range rows {
				keys = append(keys, key)
			}
		}
		out := make(map[string]any, len(keys))
		for _, key := range keys {
			row, ok := rows[key]
			if !ok {
				return nil, fmt.Errorf("missing source row %q", key)
			}
			projected, err := projectRow(row, rc, key)
			if err != nil {
				return nil, fmt.Errorf("row %q: %w", key, err)
			}
			out[key] = projected
		}
		return out, nil
	case "map_list":
		rows, ok := table.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rows=map_list requires an object table, got %T", table)
		}
		keys := rc.Keys
		if len(keys) == 0 {
			return nil, fmt.Errorf("rows=map_list requires explicit keys")
		}
		out := make([]any, 0, len(keys))
		for _, key := range keys {
			row, ok := rows[key]
			if !ok {
				return nil, fmt.Errorf("missing source row %q", key)
			}
			projected, err := projectRow(row, rc, key)
			if err != nil {
				return nil, fmt.Errorf("row %q: %w", key, err)
			}
			out = append(out, projected)
		}
		return out, nil
	case "map_sorted":
		rows, ok := table.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rows=map_sorted requires an object table, got %T", table)
		}
		keys := make([]string, 0, len(rows))
		for key := range rows {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return lessNatural(keys[i], keys[j]) })
		out := make([]any, 0, len(keys))
		for _, key := range keys {
			projected, err := projectRow(rows[key], rc, key)
			if err != nil {
				return nil, fmt.Errorf("row %q: %w", key, err)
			}
			out = append(out, projected)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported rows mode %q", rc.Rows)
	}
}

func projectRow(row any, rc recipe, sourceKey string) (orderedFields, error) {
	source, ok := row.(map[string]any)
	if !ok {
		return orderedFields{}, fmt.Errorf("source row is %T, want object", row)
	}
	values := make(map[string]any, len(rc.Order))
	keys := make([]string, 0, len(rc.Order))
	for _, name := range rc.Order {
		op := rc.Fields[name]
		if len(op.Const) > 0 {
			var value any
			if err := json.Unmarshal(op.Const, &value); err != nil {
				return orderedFields{}, fmt.Errorf("constant %q: %w", name, err)
			}
			keys = append(keys, name)
			values[name] = value
			continue
		}
		if op.Key {
			keys = append(keys, name)
			values[name] = sourceKey
			continue
		}
		value, ok := source[op.From]
		if !ok {
			if op.OmitEmpty {
				continue
			}
			if len(op.Default) == 0 {
				return orderedFields{}, fmt.Errorf("missing source field %q for %q", op.From, name)
			}
			if err := json.Unmarshal(op.Default, &value); err != nil {
				return orderedFields{}, fmt.Errorf("default %q: %w", name, err)
			}
			ok = true
		}
		if op.OmitEmpty && isEmptyValue(value) {
			continue
		}
		if len(op.EmptyAs) > 0 && isEmptyValue(value) {
			if err := json.Unmarshal(op.EmptyAs, &value); err != nil {
				return orderedFields{}, fmt.Errorf("emptyAs %q: %w", name, err)
			}
		}
		if op.As == "int" {
			converted, err := toInt(value)
			if err != nil {
				return orderedFields{}, fmt.Errorf("field %q: %w", name, err)
			}
			value = converted
		}
		if op.As == "string" {
			value = strOf(value)
		}
		if op.Trunc > 0 {
			if text, ok := value.(string); ok {
				runes := []rune(text)
				if len(runes) > op.Trunc {
					value = string(runes[:op.Trunc])
				}
			}
		}
		keys = append(keys, name)
		values[name] = value
	}
	return orderedFields{keys: keys, values: values}, nil
}

func toInt(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case float64:
		return int64(typed), nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("cannot convert %q to int", typed)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("cannot convert %T to int", value)
	}
}

// coverage reports which manifest snapshots have a generator recipe and which
// remain unmapped curated snapshots.
func coverage() (mapped, blocked, unmapped []string, err error) {
	recipes, err := parseRecipes()
	if err != nil {
		return nil, nil, nil, err
	}
	gaps, err := parseGaps()
	if err != nil {
		return nil, nil, nil, err
	}
	manifest, err := contentmeta.Load()
	if err != nil {
		return nil, nil, nil, err
	}
	extensionPaths, err := fs.Glob(modules.ContentFS(), "*/extensions/*.json")
	if err != nil {
		return nil, nil, nil, err
	}
	allPaths := make([]string, 0, len(manifest.Files)+len(extensionPaths))
	known := make(map[string]bool, len(manifest.Files)+len(extensionPaths))
	assetNames := make(map[string]bool, len(manifest.Files))
	for _, file := range manifest.Files {
		allPaths = append(allPaths, file.Path)
		known[file.Path] = true
		parts := strings.Split(file.Path, "/")
		if len(parts) == 3 && parts[1] == "assets" {
			assetNames[parts[0]+"/"+parts[2]] = true
		}
	}
	for _, path := range extensionPaths {
		parts := strings.Split(path, "/")
		if len(parts) == 3 && assetNames[parts[0]+"/"+parts[2]] {
			continue
		}
		allPaths = append(allPaths, path)
		known[path] = true
	}
	sort.Strings(allPaths)
	for _, path := range allPaths {
		_, isRecipe := recipes[path]
		_, isCustom := customGenerators[path]
		gap, isGap := gaps[path]
		switch {
		case isRecipe || isCustom:
			if isGap && gap.Status != "official_restore" && gap.Status != "project_extension" {
				return nil, nil, nil, fmt.Errorf("snapshot %q has both a generator and a source gap (%s)", path, gap.Status)
			}
			mapped = append(mapped, path)
		case isGap:
			blocked = append(blocked, path)
		default:
			unmapped = append(unmapped, path)
		}
	}
	checkPath := func(kind, path string) error {
		if known[path] {
			return nil
		}
		return fmt.Errorf("%s %q does not match any content snapshot or extension", kind, path)
	}
	for path := range recipes {
		if err := checkPath("recipe", path); err != nil {
			return nil, nil, nil, err
		}
	}
	for path := range customGenerators {
		if err := checkPath("generator", path); err != nil {
			return nil, nil, nil, err
		}
	}
	for path := range gaps {
		if err := checkPath("source gap", path); err != nil {
			return nil, nil, nil, err
		}
	}
	sort.Strings(mapped)
	sort.Strings(blocked)
	sort.Strings(unmapped)
	return mapped, blocked, unmapped, nil
}

func isEmptyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func lessNatural(a, b string) bool {
	ai, aerr := strconv.ParseInt(a, 10, 64)
	bi, berr := strconv.ParseInt(b, 10, 64)
	if aerr == nil && berr == nil {
		return ai < bi
	}
	return a < b
}
