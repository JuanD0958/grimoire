// Package assets embeds built-in templates copied into new environments.
package assets

import "embed"

// Templates holds templates/memory/*.md (the per-environment memory files).
//
//go:embed templates
var Templates embed.FS

// Workflows holds the built-in global workflows (seeded to ~/.grimoire/workflows).
//
//go:embed workflows
var Workflows embed.FS
