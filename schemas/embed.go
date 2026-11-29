// Package schemas embeds the JSON Schema for svp.yaml.
package schemas

import _ "embed"

// Manifest is the JSON Schema that every svp.yaml must satisfy.
//
//go:embed svp.schema.json
var Manifest []byte
