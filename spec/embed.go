// Package spec embeds the normative data files of the GDX specification, so
// that the checker and its users work from the same contracts.
package spec

import "embed"

// Contracts holds the directory contracts.
//
//go:embed contracts/*.yaml
var Contracts embed.FS
