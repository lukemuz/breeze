//go:build desktop

// Package ui holds the production web app for a self-contained desktop build.
package ui

import (
	"embed"
	"io/fs"
)

//go:embed desktop-dist
var assets embed.FS

func Files() fs.FS {
	root, err := fs.Sub(assets, "desktop-dist")
	if err != nil {
		panic(err)
	}
	return root
}
