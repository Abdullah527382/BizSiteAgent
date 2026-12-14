# BizDeploy

BizDeploy is an offline-first Go proof of concept that discovers synthetic Western Sydney business leads from local fixtures, records public technology clues, ranks migration opportunities, and writes a console summary plus a CSV for manual owner review.

The fixture businesses and `.example` websites are fictional. The default run makes no DNS or HTTP requests and needs no API key, paid service, or cloud account. It never contacts prospective customers.

## Requirements

- Go 1.26 or newer

## Run locally

```sh
cp .env.example .env
# Optionally edit .env, then export its values in your shell:
set -a
. ./.env
set +a
go run ./cmd/bizdeploy
```

Or use flags for the paths and lead limit:

```sh
go run ./cmd/bizdeploy -db /tmp/bizdeploy.db -csv /tmp/leads.csv -limit 5
```

The command stores seen hostnames in `bizdeploy.db` and writes the ranked report to `reports/leads.csv` by default. On the first run, up to five unique, undelivered leads are printed and exported. On later runs, delivered hostnames are not reported again; a CSV with just its header is produced when there are no new leads. The fixture provider uses configured location and query values to filter its sample candidates.

The environment variables and defaults are listed in [`.env.example`](.env.example). `BIZDEPLOY_LIMIT` must be between 1 and 100. Comma-separated `BIZDEPLOY_LOCATIONS` and `BIZDEPLOY_QUERIES` are available for the fixture provider and planned search providers.

## Validate

```sh
gofmt -w .
go vet ./...
go test ./...
go build ./...
```

## Architecture

- `cmd/bizdeploy`: CLI, configuration, signal handling, and dependency wiring.
- `internal/discovery`: provider interface, URL validation, and embedded synthetic fixture provider.
- `internal/fingerprint`: non-intrusive HTML evidence detector for website builders, hosting references, and widgets.
- `internal/enrichment`: transforms discovered public fields and technology evidence into a lead record.
- `internal/scoring`: deterministic score and stable ranking.
- `internal/storage`: SQLite persistence, hostname deduplication, and delivery state.
- `internal/notification`: console and CSV reporters; owner-only email and WhatsApp interfaces are future extension points.
- `internal/agent`: coordinates discovery, fingerprinting, scoring, persistence, and reports.
- `internal/config`: environment configuration.

See [the architecture and roadmap](docs/architecture.md) for security boundaries and planned Brave Search, hardened live fetching, optional structured LLM analysis, owner notifications, Sydney scheduling, and infrastructure work. No live integrations are stubbed as if production-ready.

## Learning and contribution notes

The code favors small interfaces and explicit dependency wiring over a framework. Scores are based only on observable sample signals; they do not imply subscription costs, private backend details, or customer pain. Contribution conventions are in [`AGENTS.md`](AGENTS.md), and GitHub Actions runs formatting, vet, tests, and compilation.
