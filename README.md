# BizDeploy

BizDeploy is an offline-first Go application and conversational agent. It discovers businesses from local fixtures or an explicitly configured Brave Search provider, records public technology clues, ranks leads deterministically, and can answer natural-language requests by selecting registered tools.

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

The environment variables and defaults are listed in [`.env.example`](.env.example). `BIZDEPLOY_LIMIT` must be between 1 and 100. Comma-separated `BIZDEPLOY_LOCATIONS` and `BIZDEPLOY_QUERIES` select locations and categories.

## Live discovery

Sign up for the [Brave Search API](https://brave.com/search/api/) and review the current [API documentation](https://api-dashboard.search.brave.com/documentation/services/web-search), account terms, storage restrictions and permitted downstream uses before enabling it. This project cannot determine the permissions of your particular licence. Review each website's terms as well; robots.txt alone is not permission to use its content.

```sh
export BIZDEPLOY_DISCOVERY_PROVIDER=brave
export BIZDEPLOY_BRAVE_API_KEY='your key'
export BIZDEPLOY_QUERIES='restaurant website,cafe website'
export BIZDEPLOY_LOCATIONS='Parramatta,Blacktown'
go run ./cmd/bizdeploy -limit 5
```

This deterministic path does not require OpenAI. Live mode never falls back to fixtures; missing credentials and search errors are reported. Live search URLs and independently observed website data are ephemeral: they are not added to SQLite or written to CSV. Results may be incomplete, and only public clues are evidence—not proof of private infrastructure, subscription cost, customer pain, or consent to contact. The application does not send outreach. Do not redirect output to a file unless your licence and the website's terms permit that use.

Live inspection can extract a name, locality and telephone number from unambiguous LocalBusiness structured data on the inspected page. These fields and category can remain empty. Contact links are reported only when observed on the inspected site. A lack of a technology indicator does not prove that technology is absent.

Default search country is `AU` (Australian English). `BIZDEPLOY_MAX_SEARCH_REQUESTS_PER_RUN` (default 10) and `BIZDEPLOY_MAX_SEARCH_REQUESTS_PER_DAY` (default 20, UTC, persisted in the configured SQLite database) bound Brave requests, including retries. Keep the same database across runs; deleting it or using another database resets the daily counter. Set provider-side spending limits too. `BIZDEPLOY_MAX_CANDIDATES_PER_RUN` defaults to 100 and `BIZDEPLOY_MAX_CONCURRENT_REQUESTS` to 5. Use small query and location lists for a first smoke test. Automated tests use mock responses, never paid API calls.

For a live smoke test, first review the applicable permissions and estimated cost, then set `BIZDEPLOY_QUERIES='cafe website'`, `BIZDEPLOY_LOCATIONS=Parramatta`, `BIZDEPLOY_MAX_SEARCH_REQUESTS_PER_RUN=1`, and `BIZDEPLOY_MAX_CANDIDATES_PER_RUN=5` before running the command above. Confirm that only public, robots-permitted sites appear and that the printed evidence matches their pages. Return to offline mode with `BIZDEPLOY_DISCOVERY_PROVIDER=fixture`.

## Website checker REST API

The standalone checker exposes only a website assessment endpoint; it does not start the agent, MCP server, or administrative tools. It reuses the bounded live inspector and does not require Brave or OpenAI credentials. Set a high-entropy server-side authentication token (at least 32 bytes) and start it locally:

```sh
export BIZDEPLOY_CHECKER_TOKEN="$(openssl rand -hex 32)"
go run ./cmd/checker
```

By default the service listens on `127.0.0.1:8081`. Configure the bind address with `BIZDEPLOY_CHECKER_ADDR` if needed; exposing it beyond localhost should only be done behind appropriate network controls. `BIZDEPLOY_MAX_CONCURRENT_REQUESTS` (default 5) bounds parallel inspections, and `BIZDEPLOY_CHECKER_MAX_REQUESTS_PER_MINUTE` (default 60) sets a global authenticated request quota. Each inspection is also time-limited, request bodies are limited to 8 KiB, and the existing inspector validates DNS results and each redirect, enforces standard HTTP(S) ports, respects robots.txt, and reads only bounded page content. The checker performs no script execution, asset fetching, port scanning, or authenticated inspection.

`GET /healthz` is unauthenticated. Assessments require `POST /api/v1/check` with HTTP bearer-token authentication and a JSON body:

```sh
curl http://127.0.0.1:8081/api/v1/check \
  -H "$(printf 'Authorization: %s %s' Bearer "$BIZDEPLOY_CHECKER_TOKEN")" \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com"}'
```

A successful response includes a request ID, input and final URL, assessment timestamp, detected technology names/categories/confidence/evidence, and limitations. The API returns no page HTML, cookies, or response headers. A missing detection is not evidence that a technology is absent; public indicators may be incomplete.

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

Live OpenAI use sends search-derived URLs and website observations to OpenAI. Only after verifying your Brave licence and OpenAI terms permit this, explicitly set `BIZDEPLOY_BRAVE_ALLOW_DOWNSTREAM=true`. Live conversation history is not persisted.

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

The server exposes `discover_businesses`, `fingerprint_website`, `enrich_business`, `score_leads`, `search_lead_database`, `get_recent_leads`, `analyse_migration`, and `generate_report`. Fixture mode never fetches candidate URLs. Live mode exposes the same registry and requires `BIZDEPLOY_BRAVE_ALLOW_DOWNSTREAM=true` after confirming that your licence and MCP client's handling of results permit downstream use. The client may itself store results.

An external MCP search provider could later be integrated behind the discovery interface, with its own licence review, request budgets and untrusted-result validation. This server does not include an external MCP client or require Node.js.

## Validate

```sh
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
go build ./...
```

## Architecture

- `cmd/bizdeploy`: CLI, configuration, signal handling, and dependency wiring.
- `internal/discovery`: provider interface, URL validation, fixture and Brave providers.
- `internal/fingerprint`: non-intrusive public website evidence detector for website builders, hosting references, and widgets.
- `internal/enrichment`: transforms discovered public fields and technology evidence into a lead record.
- `internal/scoring`: deterministic score and stable ranking.
- `internal/storage`: SQLite persistence, hostname deduplication, and delivery state.
- `internal/notification`: console and CSV reporters; owner-only email and WhatsApp interfaces are future extension points.
- `internal/agent`: coordinates discovery, fingerprinting, scoring, persistence, and reports.
- `internal/config`: environment configuration.
- `internal/llm`: provider interface, scripted/offline mock, and optional OpenAI SDK provider.
- `internal/tools`: validated JSON-schema tool registry shared by the agent and MCP server.
- `internal/mcpserver`: separate MCP stdio transport for the registered tools.
- `internal/checker`: authenticated, quota-limited website technology checker API.

See [the agent architecture and learning guide](docs/architecture.md) for the execution loop, tool calling, SQLite memory, MCP integration, and security boundaries.

## Learning and contribution notes

The code favors small interfaces and explicit dependency wiring over a framework. Scores are based only on observable sample signals; they do not imply subscription costs, private backend details, or customer pain. Contribution conventions are in [`AGENTS.md`](AGENTS.md), and GitHub Actions runs formatting, vet, tests, and compilation.
