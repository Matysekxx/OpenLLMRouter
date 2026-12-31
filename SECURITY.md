# Security Policy

OpenLLMRouter holds real credentials: your provider API keys (encrypted at rest in
SQLite), a unified `/v1` bearer token, and a dashboard account.

## Hardening tips for self-hosters

- **Keep the localhost binding.** Only set `HOST_BIND=0.0.0.0` on a network you
  trust. A server run from source (`npm run dev`, `node server/dist/index.js`) listens on all interfaces (`HOST` defaults to
  `::`); set `HOST=127.0.0.1` to keep it local. Put it behind a reverse proxy
  with TLS and auth if it must be reachable more widely. Never expose it straight to the internet.
- **Protect `ENCRYPTION_KEY` and `.env`.** They decrypt every provider key you
  have stored. Keep them out of version control, off shared drives, and backed up somewhere
  safe — losing the key means losing the stored keys. In production always set
  `ENCRYPTION_KEY` explicitly rather than relying on a generated development fallback.
- **Rotate compromised keys.** Regenerate the unified API key from the Providers page if a
  client that held it is compromised, and swap out suspect provider keys — the
  router fails over to sibling keys, so a rotation is not an outage.
