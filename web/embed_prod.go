//go:build embed

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// DistFS returns the production frontend build embedded at compile time.
func DistFS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
