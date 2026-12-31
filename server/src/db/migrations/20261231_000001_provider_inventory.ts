import type { Db } from '../types.js';

export function up(db: Db): void {
  db.exec(`
    CREATE TABLE IF NOT EXISTS catalog_auto_routes (
      model_db_id INTEGER PRIMARY KEY REFERENCES models(id) ON DELETE CASCADE
    );
    CREATE TABLE IF NOT EXISTS catalog_scans (
      key_id INTEGER PRIMARY KEY REFERENCES api_keys(id) ON DELETE CASCADE,
      attempted_ms INTEGER NOT NULL, synced_ms INTEGER, error TEXT
    );
    CREATE TABLE IF NOT EXISTS catalog_entries (
      key_id INTEGER NOT NULL REFERENCES catalog_scans(key_id) ON DELETE CASCADE,
      model_id TEXT NOT NULL, kind TEXT NOT NULL, pricing TEXT NOT NULL,
      reason TEXT, context_window INTEGER, vision INTEGER, tools INTEGER,
      last_seen_ms INTEGER NOT NULL, retired INTEGER NOT NULL DEFAULT 0,
      PRIMARY KEY (key_id, model_id)
    );
    CREATE INDEX IF NOT EXISTS catalog_entries_model ON catalog_entries(model_id);
  `);
}

export function down(db: Db): void {
  db.exec('DROP TABLE IF EXISTS catalog_auto_routes; DROP TABLE IF EXISTS catalog_entries; DROP TABLE IF EXISTS catalog_scans;');
}
