import { test } from 'node:test';
import assert from 'node:assert/strict';
import { DatabaseSync } from 'node:sqlite';
import { existsSync, readFileSync } from 'node:fs';
import { acceptsFreeAlias, localCatalogStatus } from '../server/src/services/local-catalog.ts';

for (const [platform, id] of [
  ['orcarouter', 'demo/model-free'],
  ['unorouter', 'demo/model:free'],
  ['openrouter', 'demo/model:free'],
]) {
  test(platform + ' accepts only its free alias and rejects price conflicts', () => {
    assert.equal(acceptsFreeAlias(platform, { id }), true);
    assert.equal(acceptsFreeAlias(platform, { id, isFree: false }), false);
    assert.equal(acceptsFreeAlias(platform, { id, priceNote: 'paid' }), false);
    for (const bad of ['demo/model', id + '-paid', ' ', 'demo?x=' + id]) {
      assert.equal(acceptsFreeAlias(platform, { id: bad }), false);
    }
  });
}

test('no generic alias matching for providers without a rule', () => {
  assert.equal(acceptsFreeAlias('unknown', { id: 'demo:free' }), false);
  assert.equal(acceptsFreeAlias('orcarouter', { id: 'demo:free' }), false);
  assert.equal(acceptsFreeAlias('unorouter', { id: 'demo-free' }), false);
});

test('local catalog counts enabled rows and ignores remote settings', () => {
  const db = new DatabaseSync(':memory:');
  try {
    db.exec("CREATE TABLE models(platform TEXT, source TEXT, enabled INTEGER)");
    assert.equal(localCatalogStatus(db).models, 0);
    db.exec("INSERT INTO models VALUES ('a','catalog',1),('a','user',1),('b','discovered',1),('c','discovered',0)");
    assert.deepEqual(localCatalogStatus(db), { models: 3, providers: 2, discovered: 1,
      appliedTier: 'local', appliedVersion: null, lastSyncMs: null, lastError: null });
  } finally { db.close(); }
});

test('no hosted catalog scheduler, activation or dashboard billing calls', () => {
  for (const file of ['server/src/services/catalog-sync.ts', 'server/src/scripts/export-catalog.ts']) {
    assert.equal(existsSync(new URL('../' + file, import.meta.url)), false, file);
  }
  for (const file of ['server/src/index.ts','server/src/app.ts','desktop/src/server-host.ts',
    'server/src/services/local-catalog.ts','server/src/services/declarative-config.ts',
    'client/src/App.tsx','client/src/components/keys/edit-models-dialog.tsx']) {
    assert.doesNotMatch(readFileSync(new URL('../' + file, import.meta.url), 'utf8'),
      /startCatalogSync|activateConfiguredLicense|api\.openllmrouter\.co|\/api\/premium|usePremium|syncCatalog\(/, file);
  }
});
