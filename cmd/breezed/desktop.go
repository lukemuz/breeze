//go:build desktop

package main

import "github.com/lukemuz/breeze/ui"

func init() { bundledUI = ui.Files() }
