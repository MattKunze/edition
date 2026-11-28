//go:build !embed

package web

import (
	"io/fs"
	"os"
	"testing/fstest"
)

// DistFS serves web/dist from disk when it exists so local development picks up
// freshly built frontend assets without recompiling. When the assets have not
// been built yet, it returns a minimal placeholder so the server and package
// tests still start on a fresh checkout.
func DistFS() (fs.FS, error) {
	if info, err := os.Stat("web/dist"); err == nil && info.IsDir() {
		return os.DirFS("web/dist"), nil
	}

	return fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><body><div id=\"root\"></div><p>Edition web assets are not built. Run: npm --prefix web run build</p></body></html>"),
		},
	}, nil
}
