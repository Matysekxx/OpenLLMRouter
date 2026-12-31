import { z } from 'zod';

const patterns = z.array(z.string().min(1).max(256)).max(100);
const schema = z.record(z.string(), z.object({
  include: patterns.optional(),
  exclude: patterns.optional(),
}).strict());

// Only * is special. Match literal segments in order without compiling
// operator-supplied patterns to a backtracking regular expression.
function matches(pattern: string, id: string) {
  const parts = pattern.split('*');
  if (parts.length === 1) return pattern === id;
  const first = parts.shift()!;
  const last = parts.pop()!;
  if (!id.startsWith(first) || !id.endsWith(last)) return false;
  let index = first.length;
  for (const part of parts) {
    const next = id.indexOf(part, index);
    if (next < 0) return false;
    index = next + part.length;
  }
  return index <= id.length - last.length;
}

export function catalogFilter(platform: string, globalPatterns: string[]) {
  const raw = process.env.CATALOG_FILTERS?.trim();
  const rules = raw ? schema.parse(JSON.parse(raw)) : {};
  const rule = Object.hasOwn(rules, platform) ? rules[platform] : undefined;
  return (id: string) => (!globalPatterns.length || globalPatterns.some(p => matches(p, id)))
    && (!rule?.include || rule.include.some(p => matches(p, id)))
    && !rule?.exclude?.some(p => matches(p, id));
}
