# Contributing

Bug reports and focused pull requests are welcome. For a report, provide the module version or commit, Go/Laravel Go/driver/MongoDB versions, topology, a minimal reproduction, expected and actual behavior, and sanitized errors. Never attach live credentials or customer data.

For changes, keep the existing typed API and policy semantics unless a breaking change is explicitly discussed. Add tests for failure paths and concurrency. Avoid unnecessary abstractions and unrelated refactors.

```sh
gofmt -w .
go mod tidy
go mod verify
go vet ./...
go test -race ./...
MONGODB_TEST_URI=mongodb://localhost:27017 go test -race ./...
```

For transaction changes use a disposable replica set and MONGODB_REPLICA_TEST_URI. For performance changes, follow docs/benchmarks.md. The GitHub Actions matrix is the source of truth for required checks.

Report security issues privately using SECURITY.md rather than filing a public issue.
