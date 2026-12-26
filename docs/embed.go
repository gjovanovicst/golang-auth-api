package docs

import "embed"

// Assets embeds the user guide and generated OpenAPI spec so the read-only AI tools can
// search them without depending on files in the deployment working directory.
//
//go:embed user swagger.json
var Assets embed.FS
