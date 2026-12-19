# Inshopa Engine

The Go module `inshopa.ir/engine` provides the shared commerce packages under
`core/`. It currently contains a library and independent contract tests.
The standalone HTTP server, database adapters and initializer are future work.

- Import `inshopa.ir/engine/core` for transaction and settlement coordination.
- Use `core/catalog`, `core/inventory`, `core/orders` and `core/payments`
  for commerce operations. The caller implements the storage and policy interfaces.
- Keep the calling application's access checks and transactional effects
  bound to each attempt. Contact external services outside retryable transactions.

## Checks

From this repository run `go test -race ./...`, `go vet ./...` and
`go list -deps -test ./...`. The contract tests use only the public Go
packages and the standard library. They require no database or application server.
