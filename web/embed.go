package web

import "embed"

//go:embed index.html mrs-assets/*
var Files embed.FS
