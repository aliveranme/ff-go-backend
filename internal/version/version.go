// Package version 暴露构建信息: 默认值可被 -ldflags -X 覆盖, 未覆盖时自动读取 go build 嵌入的 VCS 信息。
package version

import (
	"runtime"
	"runtime/debug"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Info 是可序列化的构建信息。
type Info struct {
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	Date           string `json:"date"`
	GoVersion      string `json:"go_version"`
	ContentVersion string `json:"content_version,omitempty"`
	ContentDigest  string `json:"content_digest,omitempty"`
}

// Get 返回当前构建信息: 显式注入的值优先, 其余从 VCS 信息补齐。
func Get() Info {
	info := Info{
		Version:   Version,
		Commit:    Commit,
		Date:      Date,
		GoVersion: runtime.Version(),
	}
	if content, err := contentmeta.Load(); err == nil {
		info.ContentVersion = content.Version
		info.ContentDigest = content.Digest
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return info
	}
	return applyBuildInfo(info, bi)
}

func applyBuildInfo(info Info, bi *debug.BuildInfo) Info {
	if info.Version == "dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = bi.Main.Version
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			if info.Commit == "none" && s.Value != "" {
				info.Commit = s.Value
				if len(info.Commit) > 7 {
					info.Commit = info.Commit[:7]
				}
			}
		case "vcs.time":
			if info.Date == "unknown" && s.Value != "" {
				info.Date = s.Value
			}
		}
	}
	return info
}
