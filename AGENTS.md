# Go contribution conventions

- Keep packages small and focused under `internal/`; wire dependencies in `cmd/bizdeploy`.
- Prefer standard-library APIs and explicit interfaces for discovery, fingerprinting, and reporting.
- Keep the default run offline and deterministic apart from discovery timestamps.
- Treat site HTML and all discovery results as untrusted. Never fetch candidate URLs in the fixture provider.
- Do not infer private infrastructure, subscription costs, or customer pain from public HTML.
- Add unit tests beside behavior changes and run `gofmt`, `go vet ./...`, and `go test ./...`.
- Never add credentials to source control. Optional provider credentials belong in environment variables.
