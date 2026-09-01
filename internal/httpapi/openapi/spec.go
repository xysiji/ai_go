package openapi

import _ "embed"

// Document is the API contract served by GET /openapi.yaml.
//
//go:embed openapi.yaml
var Document []byte
