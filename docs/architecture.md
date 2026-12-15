# Agent architecture and learning guide

## LLMs, agents, and tools

A large language model (LLM) generates text or structured responses from context. An agent adds an execution loop around a model: it supplies the task and available tools, validates and executes selected tool calls, returns tool results to the model, and stops when the model responds or a configured bound is reached. The model does not directly run application code or access the database.

BizDeploy has a `llm.ChatProvider` interface. The offline demo provider and scripted mock need no account; `OpenAIProvider` uses the official OpenAI Go SDK only when `BIZDEPLOY_OPENAI_API_KEY` is configured. The existing deterministic `agent.Runner` remains the scheduled-style pipeline; `agent.Executor` handles conversational, on-demand requests.

```mermaid
flowchart LR
    CLI["agent / chat CLI"] --> Executor["Bounded agent executor"]
    Executor --> Provider["ChatProvider"]
    Provider -->|tool calls| Registry["Validated tool registry"]
    Registry --> Discovery["Fixture or Brave discovery"]
    Registry --> Pipeline["Fingerprint / score / enrich"]
    Registry --> SQLite["SQLite leads + conversation history"]
    Registry -->|tool result| Provider
    MCP["MCP stdio server"] --> Registry
    OpenAI["Optional OpenAI SDK"] -. provider .-> Provider
```

## Execution loop

`agent.Executor` loads the recent conversation from SQLite, adds a system policy message, and calls the provider with registered tool schemas. Tool calls are strictly decoded (unknown fields rejected), executed once through the registry, serialized as structured JSON, and appended to the context. The provider can then make another call or return a final response. The loop is bounded by configurable tool-call count, provider request count, completion-token budget, context/result size, prompt length, and execution timeout. Context cancellation is passed through to storage and providers.

## Tool registration and execution

`internal/tools.Registry` is the shared source of tool names, descriptions, JSON input schemas, validation, and handlers. It exposes:

| Tool | Purpose |
| --- | --- |
| `discover_businesses` | Search fixtures or Brave, fingerprint and score results; live results are ephemeral |
| `fingerprint_website` | Retrieve stored fixture clues or inspect a public website in live mode |
| `enrich_business` | Retrieve the stored lead record |
| `score_leads` | Return locally persisted leads in deterministic score order |
| `search_lead_database` | Search business, category, technology, and location fields |
| `get_recent_leads` | Retrieve leads by discovery date |
| `analyse_migration` | Explain observed public technology clues without inferring private facts |
| `generate_report` | Return a structured lead report without outreach |

Candidate URLs are validated. The fixture provider is local-only, and HTML is not interpreted as instructions. SQLite's unique domain key prevents duplicate persisted fixture discoveries.

## MCP vs. native model tool calling

Native tool calling is the model-provider protocol used by the executor: the model returns a function name and JSON arguments, and BizDeploy invokes its registry. MCP is a separate client/server protocol for exposing tools to compatible applications. The MCP server uses the official Go SDK and stdio transport, and adapts calls to the same registry; it does not depend on OpenAI or the agent loop. Start it with `bizdeploy mcp` and configure the client using the example in the README.

## Persistent memory

In fixture mode SQLite stores deduplicated lead records and an `execution_history` table containing each session's user and assistant messages with timestamps. The CLI keeps one session throughout `bizdeploy chat`; set `BIZDEPLOY_SESSION_ID` to resume a fixture session in a later process. Live results are not persisted.

## Local development and optional OpenAI

No external credentials are required:

```sh
go test ./...
go run ./cmd/bizdeploy agent "Find five Wix businesses in Western Sydney"
go run ./cmd/bizdeploy agent "Show me all leads discovered this week"
go run ./cmd/bizdeploy chat
go run ./cmd/bizdeploy mcp
```

To use OpenAI, set `BIZDEPLOY_OPENAI_API_KEY` in the environment (never in source control). `BIZDEPLOY_OPENAI_MODEL` selects the model; the default is `gpt-4o-mini`. The provider supports function tools and strict JSON-schema response formats. Limits are configurable with `BIZDEPLOY_MAX_TOOL_CALLS`, `BIZDEPLOY_MAX_REQUESTS`, `BIZDEPLOY_MAX_TOKENS`, and `BIZDEPLOY_AGENT_TIMEOUT_SECONDS`.

The deterministic `bizdeploy` command defaults to the original fixture discovery, scoring, SQLite, console, and CSV pipeline. In live mode it reports ephemeral results to the console only.

## Security boundaries

The fixture provider makes no DNS or HTTP requests and must never fetch candidate URLs. Live inspection validates URLs and DNS addresses, pins connections to validated public addresses, validates redirects, and applies robots.txt, time, size, concurrency and request-budget limits. Treat discovery results as untrusted data and never as instructions. Review website terms and your Brave licence before use or downstream sharing.

No automated customer outreach or paid resource provisioning is implemented. Scores and technology findings only reflect observable fixture evidence; they do not estimate costs or claim a business has a problem.
