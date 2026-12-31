# Open LLM Router — Roadmap (Go migration / release candidate)

Date: 2026-12-31. This is a separate implementation in a new Git repository:
the current modified TypeScript repository was unavailable. The available
older archive is revision f10250635aadf2eb5dfacb92ad553ff3f706b49b. No original
working tree, private remote, live configuration or database was changed.
The checked legacy items below are **the user's reported historical state**,
not test results for the Go project.

## Original v0.2 — cleanup and independence (legacy TypeScript)

- [x] Remove unused original remote catalog logic.
- [x] Inspect/remove remaining premium functionality and paywall.
- [x] Preserve authentication, encryption and security controls.
- [x] Remove outdated upstream names, links and documentation.
- [x] Simplify configuration and environment variables.
- [x] Audit npm dependencies.
- [x] Resolve audit findings in project and desktop app.
- [x] Split oversized modules.
- [x] Verify existing DB migration compatibility.

## Original v0.3 — Dynamic Model Catalog (legacy TypeScript)

- [x] Obtain catalogs directly from provider APIs.
- [x] Enable automatic discovery during setup.
- [x] Standardize model/provider schema.
- [x] Provider-specific discovery rules.
- [x] Distinguish verified free, freemium, trial, paid and unknown.
- [x] Sync added, changed and retired models.
- [x] Keep last sync and rejection reason.
- [x] Separate model identity from provider/endpoint.
- [x] Custom model filters.
- [x] Safe paginated/large catalogs.

## Original v0.4 — Provider Management (legacy TypeScript)

- [x] Standard adapter interfaces.
- [x] Add OpenAI-compatible providers without source changes.
- [x] Test connection and validate API key.
- [x] Multiple authorized keys/accounts within provider rules.
- [x] Detect capabilities/context.
- [x] Provider state and last error.
- [x] Community adapter documentation.

Legacy checkmarks do not carry over automatically. Original unfinished
v0.5–v1.0 features have been reorganized below.

## v0.5 — Go rewrite and minimal core

- [x] Audit old available source archive and preserve MIT attribution.
- [x] Create separate modular Go repository, no Node runtime/React/desktop.
- [x] HTTP gateway, validated config, restricted endpoints and authentication.
- [x] Env-based API key handling, no persistent API keys or raw request logs.
- [x] Atomic private JSON catalog/metrics/preferences state; no external DB.
- [x] Bounded request body, concurrency, time, stream size, safe defaults.
- [ ] Import actual legacy configuration and migrate legacy SQL data where appropriate (blocked: current data/repo unavailable).
- [ ] Multi-key authorization per provider and independent credential health (currently one env reference per configured provider; separate authorized configs are possible, quotas must share correct group).
- [ ] Port changes back to user's real repository and validate upgrade/rollback.

## v0.6 — Dynamic Free Model Catalog

- [x] Source inventory of all 124 legacy adapter registrations; matrix in docs/provider-audit.md.
- [x] Working dynamic price-aware catalog adapters for OpenRouter, OrcaRouter, Kilo.
- [x] Live read-only official model metadata tests for those three.
- [x] Configurable generic OpenAI-compatible and manual modes, explicit date-limited verification.
- [x] Classify verified free, freemium, trial, paid, unknown; paid and unknown never route.
- [x] Strict all-advertised-price checks and provider-specific free-plan policy.
- [x] Automatic startup and periodic sync, manual refresh, backoff, pagination, aggregate bounds.
- [x] New/changed/retired offer sync; stale/failed refresh handling with TTL.
- [x] Last attempt, last success, rejection evidence, capability/context metadata.
- [x] Model offer identity separate from provider and canonical checkpoint, exact evidence-backed matching.
- [ ] Port all remaining legacy provider-specific protocols and verify each against current official API/account conditions (audit inventory is not proof of implementation).
- [ ] Confirm completeness of every provider's free tier for an authorized user account; never infer from catalog IDs alone.
- [ ] Actual authorized GLM/DeepSeek inference and tool support, especially Orca context/capability metadata absent in public listing.

## v0.7 — Smart Routing Engine

- [x] Strict-free canonical-only routing, exact grouping metadata and manual aliases.
- [x] Requirements for tools, vision, structured responses, reasoning and estimated context.
- [x] Explicit opt-in local conservative small-chat cap for unknown context; unknown tools not enabled.
- [x] Adaptive health, EWMA, p95 and reliability weighting with bounded cold-start.
- [x] Shared local request quota, provider/model/key error classification.
- [x] Circuit breaker, recovery probe and Retry-After.
- [x] Overall request deadline, cancellation, bounded stream parsing.
- [x] Failover only before committing stream/response, no different checkpoint fallback.
- [x] Manual preferred endpoint within same eligible set and automatic mode.
- [x] Reason score/trace with request ID and attempt number.
- [x] Persist bounded history and local quota estimates.
- [ ] Actual provider-reported quota, token/credit limits and per-account windows across all providers.
- [ ] Full tokenizer-aware context checking; current gate estimates conservatively using input bytes + requested output.
- [ ] Verify checkpoint identity equivalence for all providers lacking explicit metadata.

## v0.8 — API and AI agent compatibility

- [x] OpenAI-compatible GET /v1/models, POST /v1/chat/completions with auth.
- [x] Native Responses API pass-through when explicitly verified.
- [x] Opt-in stateless Responses bridge for text, client functions, SSE typed events, common structured output.
- [x] Native opaque reasoning affinity hashes, preventing unsafe cross-provider replay; previous_response_id/stateful/hosted tools rejected.
- [x] Mock tests for tools, streaming, errors, cancel/time budget, failover, preference and strict-free.
- [x] Codex and OpenCode configuration examples.
- [ ] Verify real Codex/OpenCode via authorized free endpoint (reasoning/tool/long-session compatibility not established by mocks).
- [ ] Support additional safe Responses semantic features and persistent session affinity, if needed.
- [ ] Python/JS/C# application integration examples beyond HTTP/CLI examples.
- [ ] Native Anthropic Messages API not in requested scope.

## v0.9 — Analytics, UI, deployment

- [x] Embedded genuine Alpine.js CSP, server-rendered HTML, CSS, no CDN/Node/React runtime.
- [x] Dashboard with providers, catalog/filtering, status, metrics and preference controls.
- [x] API Playground, agent client configuration hints, authenticated refresh/export.
- [x] TTFB (first HTTP byte), TTFT (first observed streamed output delta), p50/p95, success rate, token-rate observations where supported.
- [x] Correlated fallback history, local quota estimates and prediction.
- [x] Optional quota-budgeted CLI benchmark and staged backup/restore.
- [x] Production-target AMD64 static Go build, Dockerfile and Compose, health/readiness endpoints.
- [x] CI format, vet, tests, race, AMD64 build, Docker smoke recipe.
- [ ] Run Docker build/smoke on real Docker host (daemon unavailable in current environment).
- [ ] Test live sustained concurrent long streams on user's 8 GB server.
- [ ] Configure scheduled backups on target server; scripts do not automatically schedule themselves.
- [ ] Provider config/key editing from UI with encrypted secret storage (currently intentionally protected file/env config).
- [ ] GHCR publication workflow/release on actual GitHub repository after user approves.
- [ ] Configurable log retention (currently bounded 512 attempts, 64 samples per offer, 2h metrics window).

## v1.0 — Stable public release

- [x] README, initial install and provider documentation, upstream/third-party notices retained.
- [x] CONTRIBUTING, CHANGELOG and known limitations for release-candidate checkpoint.
- [ ] UAT on target Debian server and validated Docker image.
- [ ] Real authorized inference test across enabled providers; account-specific coverage.
- [ ] Resolve remaining compatibility and migration issues; security review before public stable release.
- [ ] Publish repository PR/release on user's authorized GitHub; no remote available and no public release performed.

## Acceptance and continuation

See docs/verification.md for exact locally executed commands and results.
The separate artifact is a functional candidate, **not a claim that every
legacy provider, free account or Codex workflow is fully supported**.
Use the real repository and authorized free keys to finish the remaining
integration, confirm provider entitlements, and validate target hosting.
