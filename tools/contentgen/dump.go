package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// dumpParsed writes every parsed script value as JSON, mirroring the source
// path layout. It is a debugging aid for writing snapshot recipes.
func dumpParsed(dir string, files map[string][]byte) error {
	loader := &luaLoader{files: files, cache: map[string]any{}, loading: map[string]bool{}}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.HasSuffix(strings.ToLower(name), ".lua") {
			continue
		}
		value, err := loader.parse(name)
		if err != nil {
			// UI/code modules under res/Layer are not data tables; skip them so
			// the dump only contains parseable content sources.
			continue
		}
		if _, ok := loader.cache[name]; !ok {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encoding %s: %w", name, err)
		}
		target := filepath.Join(dir, name+".json")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}
