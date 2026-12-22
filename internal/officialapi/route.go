// Package officialapi 保存官方后台的全量路由清单，并提供按域实现处理器的基础设施。
//
// 路由表由 tools/routeinventory 从官方 PHP 源码生成；业务处理器按我们的模块化
// 单体拆分到各 domain 包，不照搬官方 Controller 继承关系。
package officialapi

import "strings"

// Route 是官方后台的一条路由登记。
type Route struct {
	Method     string
	Path       string   // 官方原始路径（可能含 Slim 可选段）
	Patterns   []string // 展开可选段后的 Go ServeMux 匹配模式
	Controller string
	Action     string
	Source     string
}

// Name 返回端点名（路径前缀后的第一段）。
func (r Route) Name() string { return EndpointName(r.Path) }

// EndpointName 从官方路径提取端点名，兼容 /api/v5、/api/service* 等前缀。
func EndpointName(path string) string {
	path = strings.SplitN(path, "?", 2)[0]
	for _, prefix := range []string{
		"/api/v5/", "/api/service_android/", "/api/service_ios/", "/api/service/",
		"/api/cron/", "/api/process/", "/api/",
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
