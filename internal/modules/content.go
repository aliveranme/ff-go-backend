// Package modules embeds the compiled content snapshots shared by every domain
// module under this directory. It exists so the whole snapshot set can be
// verified against contentmeta's manifest at startup without moving files.
package modules

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed */assets/*.json
var contentFS embed.FS

// ContentFS returns the embedded content snapshots rooted at the modules
// directory; paths look like "activity/assets/goods.json".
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
// callers keep using paths like "assets/goods.json".
func ModuleFS(name string) ModuleContent {
	sub, err := fs.Sub(contentFS, name)
	if err != nil {
		panic(fmt.Sprintf("modules: embedded content for %q: %v", name, err))
	}
	return ModuleContent{FS: sub}
}
