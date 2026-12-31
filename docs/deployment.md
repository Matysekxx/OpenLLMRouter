# Deploy on Linux amd64 / Debian 13

This implementation is a lightweight gateway, not a local inference runtime. It needs network access to selected provider APIs but no GPU, Node.js, React, external SQL server, or CDN. The dashboard assets are contained in the Go binary. The application stores local catalog and router observations as files rather than requiring SQLite; see the data and migration limitations in the project documentation.

A free model listing does not establish that inference is available, nor that an account has remaining free quota. The strict-free router excludes unknown and paid offers, but the upstream provider's terms, quotas, pricing, availability and account eligibility remain authoritative. Configure only providers you authorize and review their official terms before enabling them.

## 1. Run using Docker Compose

Install Docker Engine and its Compose plugin from an approved package source. If they are not installed yet, the current official guide for Debian is https://docs.docker.com/engine/install/debian/.

Run from the repository root:

```sh
cp config.docker.example.json config.json
umask 077
cp .env.example .env
chmod 600 .env
```

Generate your own cryptographically random router token (for example `openssl rand -hex 32`) and put it after `OLR_TOKEN=` in `.env`. Do not reuse your provider API key as the router access token. Add provider keys to `.env` only if you intend to enable those providers. Do not commit this file or email/share its contents.

Edit `config.json`: all provider examples are disabled by default to avoid unintentional third-party access. Change `enabled` to `true` for one authorized provider, preserving its URL, discovery mode, and environment-variable reference. Keep `listen: "0.0.0.0:8080"` **inside the container**; Compose publishes only on the host's loopback interface. Keep `data_dir: "/var/lib/olr"` so the named volume persists catalog and analytics state.

```sh
docker compose build
docker compose up -d
docker compose ps
docker compose logs -f olr
```

Access the dashboard at http://127.0.0.1:8080/dashboard/ from the host, or via a local SSH tunnel. The dashboard accepts a router bearer token, keeps it only in tab memory, and never needs provider keys.

```sh
# On your workstation, forwarding from your Debian server:
ssh -N -L 8080:127.0.0.1:8080 your-user@your-debian-server
```

The example image runs as UID/GID 65532, has a persistent state volume, read-only root filesystem under Compose, drops capabilities, and includes system certificate roots. Docker's administrator can inspect process environment and mounted files; use a dedicated service host and trusted administrators. Never expose the router over plaintext HTTP on public networks. If you need external access, use a properly configured TLS reverse proxy, authenticate all API clients and restrict firewall access.

## 2. Run as a native Go executable

Use a supported Go release; the provided CI/build configuration targets Go 1.24.x. Security maintenance of the Go toolchain and runtime images is an operator responsibility.

```sh
# Build the native Linux AMD64 binary on a machine with Go installed.
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/olr ./cmd/olr
cp config.example.json config.json
chmod 600 config.json
```

The example binds to `127.0.0.1:8080`; it stores state under the directory containing the configuration, in `data/`. Provide the router bearer token in the configured environment variable. Provider secrets likewise remain in environment variables rather than configuration, catalog, or metrics.

```sh
# Run in Bash; prevents terminal echo during secret entry.
read -rsp 'Router token: ' OLR_TOKEN
echo
export OLR_TOKEN
# If you enabled OpenRouter, add its authorized key:
read -rsp 'OpenRouter key: ' OPENROUTER_API_KEY
echo
export OPENROUTER_API_KEY

./bin/olr -check-config -config config.json
./bin/olr -config config.json
```

For a long-running systemd installation, copy the binary to `/usr/local/bin/olr`, create a dedicated unprivileged user such as `olr`, put the configuration in `/etc/olr/config.json` with `listen` loopback and `data_dir` `/var/lib/olr`, and place authorized environment values in a root-readable `/etc/olr/olr.env` file (mode 0600). Example unit for `/etc/systemd/system/olr.service`:

```ini
[Unit]
Description=Open LLM Router
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=olr
Group=olr
EnvironmentFile=/etc/olr/olr.env
ExecStart=/usr/local/bin/olr -config /etc/olr/config.json
StateDirectory=olr
StateDirectoryMode=0700
Restart=on-failure
RestartSec=3s
PrivateTmp=true
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
UMask=0077

[Install]
WantedBy=multi-user.target
```

Ensure the user/group exist and that `/etc/olr/config.json` is readable by that account. The dedicated service account should not have sudo privileges. Then `sudo systemctl daemon-reload`, `sudo systemctl enable --now olr`, and inspect `sudo systemctl status olr` or `journalctl -u olr`.

## 3. Provider setup

Use the provider audit and verified official sources before entering credentials or consuming inference quota.

- **OpenRouter:** example disabled; enable only if you have an authorized account/key. The `openrouter` adapter interprets official zero-price listings conservatively. Do not equate name suffixes, free credits, paid fallback, or missing pricing fields with verified free.
- **OrcaRouter:** example disabled; the `orcarouter` adapter discovers listings from its official API. Use your own `ORCAROUTER_API_KEY`; check account eligibility and current free model restrictions. Do not purchase credits merely to use this free-only service. Model capabilities not reported by the provider remain unknown unless independently verified. The Orca example uses an explicit `unknown_context_limit: 4096`, allowing small basic chat requests only without alleging a verified context window; set it to 0 for strict known-context-only routing. Unknown tools, reasoning, vision or structured output remain disallowed.
- **Kilo:** example disabled and keyless; opt in only after accepting the anonymous inference terms. The service may log/use prompts, and it does not offer a provider BYOK key in this mode. Do not send sensitive source code, personal data or confidential prompts to anonymous endpoints without authorization. Review model-specific terms and quota limits.
- **Custom OpenAI-compatible provider:** replace the placeholder domain with the official API base URL, normally ending in `/v1`. Set the environment variable name in `api_key_env` and provide its value out of band. Generic listings are not evidence of zero cost. Use `rules` with exact IDs and verified source links for explicitly allowlisted free offers. The configuration is controlled by an operator and only that operator should be able to modify it. Plain HTTP is only for deliberately isolated local test endpoints.

For explicit price and checkpoint rules, a rule has this shape (placeholder, not a known actual model):

```json
{
  "id": "<exact-provider-model-id>",
  "canonical": "<verified-same-checkpoint-id>",
  "tier": "verified_free",
  "evidence": "https://provider.example.invalid/official-free-plan",
  "free_until": "2027-01-01T00:00:00Z",
  "capabilities": {
    "tools": true,
    "context": 32768,
    "vision": false,
    "reasoning": false,
    "structured": false,
    "responses": false
  }
}
```

The example rule is intentionally **not** preinstalled. Verify every field and replace placeholders before use. A rule is an explicit operator assertion, not an independent price check; set a conservative expiry and re-verify the provider source. Only reuse a canonical ID for demonstrably identical models, not for models with similar marketing names. Configure request limits and `quota_group` for shared allowances; tracked quota estimates are local to this router, not complete upstream account consumption.

The `translate_responses` setting opts a compatible Chat Completions provider into the router's supported stateless Responses bridging. Leave it disabled until the endpoint has been verified for the requested functions. Native Responses support must be indicated in verified capabilities. Translation cannot assume provider-side conversation state, opaque reasoning items, unsupported tool kinds, or every Responses feature. Native Responses permits client-defined custom tools; the bridge rejects them (it can translate function tools only). A prompt cache key is a cache-only hint and is not forwarded by the bridge. Native opaque reasoning can continue only on its originating offering while the in-memory hashed affinity is retained (up to 24h / 4096 entries); restart or expiry requires visible-history replay. Check the compatibility limitations and test the actual coding workflow.

After config changes, restart the service. Catalog contents refresh on the configured interval; the dashboard offers a manual sync as well. A listing can be retained temporarily after a discovery failure, but stale verification must not become an infinite authorization for free inference.

## 4. Check health and the catalog

In a shell with `OLR_TOKEN` set locally:

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -sS -i http://127.0.0.1:8080/readyz
curl -fsS -H "Authorization: Bearer ${OLR_TOKEN}" http://127.0.0.1:8080/v1/models
curl -fsS -H "Authorization: Bearer ${OLR_TOKEN}" http://127.0.0.1:8080/admin/state
```

Choose an exact canonical model ID from `/v1/models`. An empty list means no currently eligible verified-free offerings; check provider configuration and sync status. Avoid testing paid/unknown models.

A small live inference test deliberately consumes provider quota. Run this only after checking free eligibility (replace the ID placeholder):

```sh
curl -fsS http://127.0.0.1:8080/v1/chat/completions \
  -H "Authorization: Bearer ${OLR_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"model":"<canonical-id>","messages":[{"role":"user","content":"Reply with OK."}],"max_tokens":8,"stream":false}'
```

The dashboard has a similar optional non-streaming test. Do not enter sensitive prompts. A successful test of Chat Completions alone does not establish Responses / Codex compatibility.

## 5. Codex and OpenCode setup

Use the API endpoint reached through localhost or SSH tunnel, or an authorized HTTPS URL. The snippets show client configuration, not a claim that every free upstream model is compatible.

### Codex CLI

Current official configuration reference (checked 2026-12-31): https://learn.chatgpt.com/docs/config-file/config-reference and custom provider guidance https://learn.chatgpt.com/docs/config-file/config-advanced . Codex supports the Responses wire API, so chat-only endpoints need a verified translator or native Responses implementation.

Export the **router token** into `OLR_TOKEN` on your Codex machine. Edit `~/.codex/config.toml`, merging with existing settings rather than overwriting them:

```toml
model = "<canonical-id>"
model_provider = "olr"

[model_providers.olr]
name = "Open LLM Router"
base_url = "http://127.0.0.1:8080/v1"
env_key = "OLR_TOKEN"
wire_api = "responses"
supports_websockets = false
```

Select a canonical model that can satisfy tool calls, your context/window needs, and Responses semantics. Configure a model context/window only when verified for that model. Test with a minimal `codex exec "Reply with OK; do not modify any files."` in a disposable project before allowing more consequential work. Tool results, long-session behavior, unsupported opaque reasoning and stateful previous-response semantics must be checked separately. Live compatibility with Codex is not established by these configuration keys alone.

### OpenCode

Official current custom provider schema (checked 2026-12-31): https://opencode.ai/docs/providers/ . Older OpenCode versions may use a different local configuration schema. Match your installed version; this example is for the current documentation:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "olr/<canonical-id>",
  "providers": {
    "olr": {
      "name": "Open LLM Router",
      "env": ["OLR_TOKEN"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {
        "baseURL": "http://127.0.0.1:8080/v1"
      },
      "models": {
        "<canonical-id>": {
          "name": "Gateway model"
        }
      }
    }
  }
}
```

The model key must match a canonical ID shown by the gateway (the client prefixes it with `olr/`). You can also experiment with documented gateway model discovery using `"discovery": {"format": "openai"}` in the provider entry. That configuration is version-dependent; explicit model IDs are simpler to diagnose. For older supported client versions consult their pinned documentation. Real OpenCode workflows need actual provider credentials and end-to-end testing.

## 6. Backup and restore

The service's configuration and state are separate. Back up the configuration and environment file separately and protect the latter at least as well as the actual provider keys. Avoid copying secrets into source archives.

For a consistent offline snapshot of the Compose named state volume, stop the router before copying its files:

```sh
umask 077
docker compose stop olr
docker compose run --rm --no-deps -T --entrypoint /bin/busybox olr \
  tar czf - -C /var/lib/olr . > "olr-state-$(date -u +%Y%m%dT%H%M%SZ).tgz"
docker compose up -d
```

Check backup integrity with `gzip -t <backup>.tgz` and inspect its known paths with `tar -tzf <backup>.tgz`. Do not restore an archive from an untrusted source. For restore, stop the router and restore **into a new empty volume** (or retain a backup of the current volume) using the same service UID, for example use the same command with `tar xzf - -C /var/lib/olr < <backup>.tgz` after provisioning a dedicated empty volume. Re-check ownership and readiness before resuming the service.

A native installation can stop `olr.service` and archive `/var/lib/olr` with `tar`, leaving file ownership and mode protected. Schedule maintenance snapshots separately; automatic backup scheduling is not implemented by this dashboard.

## 7. Build/CI and operational limitations

```sh
gofmt -l cmd internal
go vet ./...
go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/olr ./cmd/olr
sha256sum -c third_party/alpine.sha256
```

The repository CI checks formatting, tests, race detector, target build and Docker smoke lifecycle. It intentionally does not send actual provider inference traffic or include real keys. A Docker CI smoke test verifies the health endpoint, dashboard, bearer auth behavior and container user. Running it requires a Docker daemon; if absent locally, only the file definition and non-container tests can be verified.

Administration UI is read-only for provider definitions; edit the local config file to add/remove providers or rotate environment credentials. The model catalog can request a preferred endpoint or restore automatic routing; preferences are hints, not overrides of strict-free, quota, capability or health checks. Catalog filtering and availability indicators are derived from router records, not independent live health probes. It displays the latest bounded attempts and estimates rather than inventing provider billing/usage telemetry. Actual working free inference still depends on authorized keys, availability, terms, capabilities and quota. Use the bounded benchmark and private staged backup helpers in [tools.md](tools.md); the benchmark explicitly prevents upstream fallback for each sample.

Optional local browser integration smoke uses a fixture server and an available Chromium + Python Playwright installation, with no real provider traffic:

```sh
# Terminal 1
go run ./internal/web/testdata/browser
# Terminal 2
python3 internal/web/testdata/browser/smoke.py /path/to/chromium
```

The smoke checks token rejection and login, provider/metrics display, Alpine panel navigation, catalog filters, preferred endpoint set/clear, chat playground, config display, no browser token persistence, explicit lock, page errors/CSP and narrow viewport horizontal fit.
