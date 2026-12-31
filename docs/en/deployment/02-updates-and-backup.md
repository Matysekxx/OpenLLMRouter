**English** · [简体中文](../../zh-cn/deployment/02-updates-and-backup.md)

# Updates and backup

Keeping a Docker deployment current, protecting the SQLite data volume, and making installs reproducible with declarative configuration.

## Upgrading the container

Run `docker compose up --build -d` after updating the checkout. Preserve the data volume and the same `ENCRYPTION_KEY`.

## Backing up the SQLite data volume

Everything that matters lives in one place: the named volume `openllmrouter-data` mounted at `/app/server/data`, containing the SQLite database (`freeapi.db`, or wherever `FREEAPI_DB_PATH` points), its `-wal`/`-shm` sidecars, and the `.encryption-key` file for dev-style installs. Back up all of it together, and keep the matching `ENCRYPTION_KEY` safe — without it, backed-up provider keys are undecryptable ciphertext.

Built-in encrypted backups (recommended, zero downtime). OpenLLMRouter can push an encrypted backup of the live database on a schedule:

```env
FREEAPI_DB_BACKUP_PATH=/app/server/data/openllmrouter.db.backup
# or:
FREEAPI_DB_BACKUP_URL=https://example.com/openllmrouter.db.backup
FREEAPI_DB_BACKUP_TOKEN=optional-bearer-token
FREEAPI_DB_BACKUP_KEY=64-char-hex-backup-key        # defaults to ENCRYPTION_KEY
FREEAPI_DB_BACKUP_INTERVAL_MS=300000
```

`FREEAPI_DB_BACKUP_TARGET` is a third name for the same setting. It takes a file path or a URL and, if set, wins over `FREEAPI_DB_BACKUP_URL` and `FREEAPI_DB_BACKUP_PATH` (in that order).

Restore semantics: when the configured database file is missing at startup, OpenLLMRouter restores the backup before migrations run; while the server is running it uploads a fresh encrypted backup periodically. On hosts with ephemeral disks this is the primary protection.

Volume snapshot (plain Docker approach). The standard pattern works unchanged:

```bash
docker run --rm -v openllmrouter-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/openllmrouter-data.tar.gz -C /data .
```

Because the server keeps the database open (WAL mode), prefer doing this while the container is stopped (`docker compose stop`) so you capture a quiescent copy, then `docker compose start`.

## Declarative config & catalog controls (#f4cd7b4)

For repeatable Docker/server installs, OpenLLMRouter can apply a JSON config on every boot. Set `FREEAPI_CONFIG_PATH=/path/to/config.json`, or put the same JSON inline in `FREEAPI_CONFIG_JSON`. The application is idempotent: existing keys, custom providers, model edits, fallback rows, and routing settings are updated instead of duplicated, after migrations, on every boot.

```json
{
  "keys": [
    { "platform": "groq", "key": "gsk_...", "label": "main" },
    { "platform": "google", "key": "AIza...", "enabled": true }
  ],
  "customProviders": [
    {
      "baseUrl": "http://host.docker.internal:11434/v1",
      "label": "Ollama",
      "models": [
        { "model": "llama3.1:8b", "displayName": "Local Llama", "supportsTools": true }
      ]
    }
  ],
  "models": [
    {
      "platform": "groq",
      "modelId": "llama-3.3-70b-versatile",
      "displayName": "Llama 3.3 70B",
      "supportsTools": true,
      "fallbackEnabled": true
    }
  ],
  "routing": { "strategy": "balanced" }
}
```

If two custom endpoints serve the same model id, add `"endpoint"` to a `models` or `fallback` entry to say which one you mean — the endpoint's URL, or the short handle the dashboard shows next to it. Without it, an entry that matches more than one endpoint is skipped with a `[config]` warning in the server log, rather than applied to an arbitrary one:

```json
{
  "models": [
    { "platform": "custom", "modelId": "deepseek-v3.1", "endpoint": "https://relay-b.example.com/v1", "enabled": false }
  ]
}
```
