package storefront

import _ "embed"

// OpenAPI is the portable buyer surface. Each host adds its own authentication.
//
//go:embed openapi.json
var OpenAPI string
