// Package assets embeds built-in templates copied into new environments.
package assets

import "embed"

// Templates holds templates/memory/*.md (the per-environment memory files).
//
//go:embed templates
var Templates embed.FS

// Workflows holds the built-in global workflows (seeded to ~/.grimoire/workflows).
//
//go:embed all:workflows
var Workflows embed.FS

// Protected holds the protected built-in workflows (ADR-0016): protected/<id>/
// plus the shared protected/_protocols. It is a separate root from Workflows
// on purpose, so seeding, the built-in status check and "U" never see it. It
// is written to ~/.grimoire/runtime/protected at every start.
//
//go:embed all:protected
var Protected embed.FS

// PreviousWorkflows lists hashes of files shipped by earlier built-in
// releases (regenerate when changing assets/workflows; see docs).
//
//go:embed workflows-previous.json
var PreviousWorkflows []byte
