// Package contracts provides the built-in, versioned plugin interface definitions.
package contracts

import "embed"

//go:embed plugin.json
var Files embed.FS
