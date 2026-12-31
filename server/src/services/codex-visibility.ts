import { getSetting, setSetting } from '../db/index.js';

const KEY = 'openllmrouter_codex_hidden_ids';

export function hiddenCodexIds(): Set<string> {
  try {
    const value: unknown = JSON.parse(getSetting(KEY) ?? '[]');
    if (Array.isArray(value)) return new Set(value.filter((id): id is string => typeof id === 'string'));
  } catch { /* malformed settings: use default */ }
  return new Set();
}

export function setCodexVisibility(id: string, visible: boolean): void {
  const hidden = hiddenCodexIds();
  if (visible) hidden.delete(id); else hidden.add(id);
  setSetting(KEY, JSON.stringify([...hidden].sort()));
}
