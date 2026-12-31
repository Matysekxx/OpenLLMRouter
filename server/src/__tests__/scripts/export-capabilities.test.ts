import { afterAll, expect, it } from 'vitest';
import { capabilityExporter } from '../catalog-export-capabilities.js';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { getDb, initDb, setSetting } from '../../db/index.js';
import { resolveCatalogCapabilities } from '../../lib/model-capabilities.js';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'export-capabilities-'));
afterAll(() => { getDb().close?.(); fs.rmSync(dir, { recursive: true, force: true }); });

it('exports unchecked, explicitly disabled, locally overridden and uncached routes separately (#2260)', () => {
  const dbPath = path.join(dir, 'test.db');
  initDb(dbPath);
  const db = getDb();
  const ids = ['gpt-4o', 'relay/gpt-4o', 'vendor/gpt-4o', 'unknown'];
  for (const id of ids) {
    db.prepare(`INSERT INTO models(platform,model_id,display_name,intelligence_rank,speed_rank,supports_vision,supports_tools)
      VALUES ('fixture',?,?,50,50,0,0)`).run(id,id);
  }
  setSetting('catalog_applied_json', JSON.stringify({ models: [
    { platform: 'fixture', modelId: ids[0], supportsVision: null },
    { platform: 'fixture', modelId: ids[1], supportsVision: false, supportsTools: false },
    { platform: 'fixture', modelId: ids[2], supportsVision: null, supportsTools: null },
  ] }));
  db.prepare('INSERT INTO model_overrides(platform,model_id,overrides_json) VALUES (?,?,?)')
    .run('fixture', ids[2], JSON.stringify({ supportsTools: false, catalogDefaults: {supportsTools: true} }));
  const capability = capabilityExporter(db);
  const rows = ids.map(modelId => ({
    platform: 'fixture', modelId,
    supportsVision: capability('fixture', modelId, 'supportsVision', 0),
    supportsTools: capability('fixture', modelId, 'supportsTools', 0),
  }));
  expect(rows.map(r => [r.supportsVision,r.supportsTools])).toEqual([[null,null],[false,false],[null,false],[false,false]]);
  expect(resolveCatalogCapabilities(rows[0])).toMatchObject({ supportsVision: 1, supportsTools: 1 });
  expect(resolveCatalogCapabilities(rows[1])).toMatchObject({ supportsVision: 0, supportsTools: 0 });
});
