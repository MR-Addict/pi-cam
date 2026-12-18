package webui

import (
	"embed"
	"io/fs"
)

// dist is produced by `pnpm build` in web/ (see Makefile).
//
//go:embed all:dist
var embedded embed.FS

// FS returns the built single-page application rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
