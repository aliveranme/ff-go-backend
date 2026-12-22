package version

import (
	"runtime/debug"
	"testing"
)

func TestApplyBuildInfo(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "8ab49767514e2c7232a9f2b992bba09a279394a4"},
			{Key: "vcs.time", Value: "2026-12-22T07:06:00Z"},
		},
	}

	got := applyBuildInfo(Info{Version: "dev", Commit: "none", Date: "unknown", GoVersion: "go1.27.5"}, bi)

	if got.Version != "v1.2.3" {
		t.Errorf("Version = %q, want v1.2.3", got.Version)
	}
	if got.Commit != "8ab4976" {
		t.Errorf("Commit = %q, want 8ab4976", got.Commit)
	}
	if got.Date != "2026-12-22T07:06:00Z" {
		t.Errorf("Date = %q", got.Date)
	}
}

func TestApplyBuildInfoDevel(t *testing.T) {
	bi := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}

	got := applyBuildInfo(Info{Version: "dev", Commit: "none", Date: "unknown"}, bi)

	if got.Version != "dev" || got.Commit != "none" || got.Date != "unknown" {
		t.Errorf("devel 构建不应覆盖占位值, got %+v", got)
	}
}

func TestApplyBuildInfoKeepsExplicit(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "8ab49767514e2c7232a9f2b992bba09a279394a4"},
			{Key: "vcs.time", Value: "2026-12-22T07:06:00Z"},
		},
	}
	base := Info{Version: "v9.9.9", Commit: "abc1234", Date: "2026-01-01T00:00:00Z"}

	if got := applyBuildInfo(base, bi); got != base {
		t.Errorf("ldflags 显式注入的值被覆盖: got %+v, want %+v", got, base)
	}
}

func TestGet(t *testing.T) {
	info := Get()
	if info.GoVersion == "" {
		t.Error("GoVersion 为空")
	}
}
