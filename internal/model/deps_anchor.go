//go:build deps

// Package model holds Edition's canonical domain structs and the interfaces
// that connect its independently developed subsystems.
//
// This file only exists to anchor the third-party modules that Wave 1
// subsystems compile against. It is excluded from normal builds by the `deps`
// build tag, but `go mod tidy` still loads it, so every pinned dependency
// stays in go.mod/go.sum even before the packages that use them land.
package model

import (
	_ "codeberg.org/readeck/go-readability/v2"
	_ "github.com/jackc/pgx/v5"
	_ "github.com/microcosm-cc/bluemonday"
	_ "github.com/mmcdole/gofeed"
	_ "github.com/pgvector/pgvector-go"
	_ "github.com/yuin/goldmark"
	_ "golang.org/x/crypto/bcrypt"
	_ "golang.org/x/net/html"
	_ "modernc.org/sqlite"
)
