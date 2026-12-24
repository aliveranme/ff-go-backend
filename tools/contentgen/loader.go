package main

import (
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/luaparse"
)

// luaLoader resolves `require("script.a.b")` references against the collected
// official script tree.
type luaLoader struct {
	files   map[string][]byte
	cache   map[string]any
	loading map[string]bool
}

func (l *luaLoader) parse(path string) (any, error) {
	if value, ok := l.cache[path]; ok {
		return value, nil
	}
	src, ok := l.files[path]
	if !ok {
		return nil, fmt.Errorf("missing lua source %q", path)
	}
	if l.loading[path] {
		return nil, fmt.Errorf("cyclic require at %q", path)
	}
	l.loading[path] = true
	defer delete(l.loading, path)
	value, err := luaparse.ParseWithRequire(src, func(module string) (any, error) {
		target := strings.ReplaceAll(module, ".", "/") + ".lua"
		if !strings.HasPrefix(target, "res/") {
			target = "res/" + target
		}
		return l.parse(target)
	})
	if err != nil {
		return nil, err
	}
	l.cache[path] = value
	return value, nil
}
