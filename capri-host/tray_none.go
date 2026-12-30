//go:build !(linux || windows || (darwin && cgo))

package main

import "context"

const hasTray = false

func runTray(context.Context, *App, *Web) {}
