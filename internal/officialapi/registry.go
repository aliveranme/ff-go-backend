package officialapi

import (
	"net/http"
	"sort"
	"sync"
)

// Handler 是官方路由的业务处理器。请求解密/响应加密由上层中间件负责，
// 这里只关心业务语义，避免把官方 Controller 的继承结构搬进 Go。
type Handler func(http.ResponseWriter, *http.Request)

// Registry 按 method+pattern 保存已实现的官方路由。
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewRegistry 构造路由注册表。
func NewRegistry() *Registry {
	return &Registry{handlers: make(map[string]Handler)}
}

// Key 返回 method+pattern 的唯一键。
func Key(method, pattern string) string { return method + " " + pattern }

// Handle 注册一个已实现路由。
func (r *Registry) Handle(method, pattern string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[Key(method, pattern)] = h
}

// Lookup 查询处理器。
func (r *Registry) Lookup(method, pattern string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[Key(method, pattern)]
	return h, ok
}

// Count 返回已注册处理器数量。
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.handlers)
}

// Install 把已注册处理器挂到 mux；未实现路由不会注册，也不会伪造成功。
func (r *Registry) Install(mux *http.ServeMux) {
	r.mu.RLock()
	keys := make([]string, 0, len(r.handlers))
	for key := range r.handlers {
		keys = append(keys, key)
	}
	r.mu.RUnlock()
	sort.Strings(keys)
	for _, key := range keys {
		h, ok := r.Lookup(splitKey(key))
		if ok {
			mux.HandleFunc(key, h)
		}
	}
}

// Missing 返回官方路由表中尚无处理器的路由。
func (r *Registry) Missing() []Route {
	var out []Route
	for _, route := range Routes {
		missing := false
		for _, pattern := range route.Patterns {
			if _, ok := r.Lookup(route.Method, pattern); !ok {
				missing = true
				break
			}
		}
		if missing {
			out = append(out, route)
		}
	}
	return out
}

// Coverage 返回已实现路由数（按 route 计）与官方总数。
func (r *Registry) Coverage() (implemented, total int) {
	missing := len(r.Missing())
	return len(Routes) - missing, len(Routes)
}

func splitKey(key string) (method, pattern string) {
	for i := range len(key) {
		if key[i] == ' ' {
			return key[:i], key[i+1:]
		}
	}
	return key, ""
}
