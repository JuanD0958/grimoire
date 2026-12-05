// Package schemas embeds the JSON Schemas for every Grimoire YAML file.
package schemas

import "embed"

// FS holds *.schema.json files, keyed by file name.
//
//go:embed *.schema.json
var FS embed.FS
