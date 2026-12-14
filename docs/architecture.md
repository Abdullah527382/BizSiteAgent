# Architecture and roadmap

## Current proof of concept

`cmd/bizdeploy` loads environment configuration and wires interchangeable provider interfaces into `internal/agent`. The mock discovery provider returns embedded, clearly synthetic `.example` websites and local HTML snippets; the fingerprinting engine only parses those snippets and makes no DNS or HTTP requests. It identifies public HTML evidence, not private hosting infrastructure.

The runner validates candidate and contact URLs, fingerprints and scores each candidate, enriches the lead record with the discovery fields and evidence, then inserts new hostnames into SQLite. A unique hostname prevents duplicate records. The highest-scoring undelivered leads (five by default) are sent to the console and CSV reporters and marked delivered only after successful reporting. A failed report leaves leads eligible for a later run.

Scoring is deterministic and based only on observable fixture signals: site availability, HTTPS, target category, platform indicators, and evidence confidence. It does not estimate subscription costs or claim a business has a problem.

The discovery, fingerprint, LLM, and reporting interfaces are integration boundaries for future provider adapters, including MCP-backed tools; no MCP client or server is included in this offline POC.

## Security boundaries

This version has no network discovery or fetcher, API integrations, LLM, or customer outreach. URL checks reject malformed schemes, credentials, local hostnames, metadata names, and non-public literal IPs. The checks are not a substitute for safe outbound networking: any future HTTP provider must independently constrain DNS resolution and pin the validated destination through connection establishment, validate every redirect, use strict timeouts and response limits, and rate-limit requests. Never parse untrusted website text as instructions.

CSV and console are the only reporters. They are for the configured BizDeploy owner; prospective customers are never contacted.

## Future milestones

1. Replace or augment the fixture provider with a policy-compliant Brave Search provider; load queries and target locations from configuration and honor discovery policies.
2. Introduce a hardened public-site fetcher with DNS/IP checks, redirect validation, robots.txt and terms review, response limits, bounded concurrency, and rate limiting before enabling live fingerprinting.
3. Add optional structured-JSON LLM enrichment behind an interface, with schema validation and a useful no-key mode.
4. Add Resend email and Twilio WhatsApp owner-only notification implementations, with explicit destination configuration.
5. Add operational features: Australia/Sydney systemd timers (discovery at 02:00, delivery at 07:00), deployment hardening, monitoring, and Terraform for least-privilege DigitalOcean provisioning.
6. Add additional platform/widget signatures and evidence-focused fixture tests as the target set evolves.

No cloud resources or external services are provisioned by this POC.
