# BizDeploy

BizDeploy is an offline-first Go application and conversational agent. It discovers synthetic Western Sydney business leads from local fixtures, records public technology clues, ranks leads deterministically, and can answer natural-language requests by selecting registered tools.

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

## Use the agent

Without an API key the CLI uses an offline demonstration provider. It supports fixture discovery and SQLite lead retrieval:

```sh
go run ./cmd/bizdeploy agent "Find five Wix businesses in Western Sydney"
go run ./cmd/bizdeploy agent "Show me all leads discovered this week"
go run ./cmd/bizdeploy chat
```

In chat, enter follow-up requests in the same process; type `exit` to stop. Set `BIZDEPLOY_SESSION_ID` to resume the same persisted conversation later. The mock provider is intentionally small and deterministic; use scripted mock responses in tests for multi-step scenarios.

To enable OpenAI, provide a key through the environment and optionally choose a model. No credentials are committed or needed for tests:

```sh
export BIZDEPLOY_OPENAI_API_KEY="..."
export BIZDEPLOY_OPENAI_MODEL="gpt-4o-mini"
go run ./cmd/bizdeploy agent "Find five Wix businesses in Western Sydney"
```

Requests have configurable tool-call, request, token, prompt-size, and timeout bounds. Defaults and allowed ranges are in [`.env.example`](.env.example).

## MCP server

Run the local stdio server with:

```sh
go run ./cmd/bizdeploy mcp
```

Add it to a compatible MCP client's server configuration, for example:

```json
{
  "mcpServers": {
    "bizdeploy": {
      "command": "go",
      "args": ["run", "./cmd/bizdeploy", "mcp"],
      "env": {"BIZDEPLOY_DB_PATH": "/path/to/bizdeploy.db"}
    }
  }
}
```

The server exposes `discover_businesses`, `fingerprint_website`, `enrich_business`, `score_leads`, `search_lead_database`, `get_recent_leads`, `analyse_migration`, and `generate_report`. These tools only use local fixtures and SQLite; they do not fetch candidate URLs or contact businesses.

## Validate

```sh
test -z "$(gofmt -l .)"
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
- `internal/llm`: provider interface, scripted/offline mock, and optional OpenAI SDK provider.
- `internal/tools`: validated JSON-schema tool registry shared by the agent and MCP server.
- `internal/mcpserver`: separate MCP stdio transport for the registered tools.

See [the agent architecture and learning guide](docs/architecture.md) for the execution loop, tool calling, SQLite memory, MCP integration, and security boundaries.

## Learning and contribution notes

The code favors small interfaces and explicit dependency wiring over a framework. Scores are based only on observable sample signals; they do not imply subscription costs, private backend details, or customer pain. Contribution conventions are in [`AGENTS.md`](AGENTS.md), and GitHub Actions runs formatting, vet, tests, and compilation.
