package web

import "embed"

// Assets bundles the HTML templates and static CSS/JS files into the binary.
//
//go:embed templates static
var Assets embed.FS
