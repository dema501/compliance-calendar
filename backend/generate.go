// Package backend contains go:generate directives for OpenAPI code generation.
package backend

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.8.1 --config=oapi-codegen.yaml ../api/openapi.yaml
//go:generate bun ../frontend/node_modules/openapi-typescript/bin/cli.js ../api/openapi.yaml -o ../frontend/src/api/schema.gen.ts
//go:generate bun fmt ../frontend/src/api/schema.gen.ts
