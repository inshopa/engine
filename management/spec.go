package management

import _ "embed"

// OpenAPI is the portable seller surface. Each host adds its own authentication.
//
//go:embed openapi.json
var OpenAPI string
