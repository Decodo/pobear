// Package browsers embeds the browser manifests that ship with pobear.
package browsers

import "embed"

//go:embed *.yaml
var FS embed.FS
