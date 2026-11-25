//go:build windows

// Package ui —— 客户端本地界面资产（go:embed 内嵌进单 exe）。
package ui

import (
	"embed"
	"io/fs"
)

//go:embed app.html
var appHTML []byte

//go:embed assets
var assetsFS embed.FS

// AppHTML 壳页面（服务器 / 终端 / 文件 一体）。
func AppHTML() []byte { return appHTML }

// Assets 静态资产（xterm.js 等）。
func Assets() fs.FS { return assetsFS }
