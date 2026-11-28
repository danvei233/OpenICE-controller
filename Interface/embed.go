// Package contracts provides the built-in, versioned plugin interface definitions.
package contracts

import "embed"

//go:embed *.json
var Files embed.FS
