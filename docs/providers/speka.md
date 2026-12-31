# Speka

Speka uses `https://speka.me/v1` with bearer authentication and OpenAI-compatible
chat completions (including streaming) and embeddings. Add a key in the Keys
page or import it as `SPEKA_API_KEY` in a key file; `speka` is also recognized
in imported auth JSON. This provider is not Speko.ai.

Speka is **paid**. An account costs nothing, but calls need paid credit or a
plan, and answer `402` without one. The free $1 per month that Speka had in
September 2026 is gone. Saved keys still work; the dashboard no longer offers
Speka for new keys (#2620).

Check **Provider inventory** for models available to your account. Only eligible free chat models are registered automatically.

Key validation uses a nonexistent model against the authenticated chat
endpoint. A controlled `400/model_not_found` confirms authentication without
running inference. `/models` is public and cannot validate a key. Authentication
errors are rejected; quota errors and outages remain inconclusive.

The embedding integration preserves the requested model and checks vector
dimensions through the existing embedding router. The separately tested
`nvidia/nemotron-3-embed-1b` route returned 2,048-dimensional vectors. Do not
assume interchangeability with another model merely because dimensions match.

Sources, checked 2026-12-25: [API reference](https://speka.me/docs),
[pricing](https://speka.me/pricing).
