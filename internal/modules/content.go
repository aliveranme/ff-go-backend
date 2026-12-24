// Package modules embeds the compiled official content snapshots
// (*/assets/*.json) and project extension snapshots (*/extensions/*.json)
// shared by every domain module under this directory. Manifest verification
// covers only the official assets; extensions never enter the manifest.
package modules

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed */assets/*.json */extensions/*.json
var contentFS embed.FS

// ContentFS returns the embedded content snapshots rooted at the modules
// directory; official paths look like "activity/assets/goods.json" and full
// extension snapshots like "biwu/extensions/content.json".
func ContentFS() fs.FS { return contentFS }

// ModuleContent is one module's embedded asset tree with the embed.FS
// conveniences (ReadFile) that callers already rely on.
type ModuleContent struct {
	fs.FS
}

// ReadFile returns the named file from the module's embedded assets.
func (m ModuleContent) ReadFile(name string) ([]byte, error) {
	return fs.ReadFile(m.FS, name)
}

// ModuleFS returns one module's asset tree rooted at that module directory, so
// callers keep using paths like "assets/goods.json" or "extensions/content.json".
func ModuleFS(name string) ModuleContent {
	sub, err := fs.Sub(contentFS, name)
	if err != nil {
		panic(fmt.Sprintf("modules: embedded content for %q: %v", name, err))
	}
	return ModuleContent{FS: sub}
}
