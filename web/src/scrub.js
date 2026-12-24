// Takes secrets out of a text before it goes to Sentry: the same rules as
// core/model's Scrub.kt, where each is explained.
const RULES = [
  [/magnet:[^\s"'<>]+/gi, 'magnet:[hidden]'],
  [/JSON input:[\s\S]*/gi, 'JSON input: [hidden]'],
  [/(Unexpected [^,]*,)[\s\S]*(is not valid JSON)/gi, '$1 [hidden] $2'],
  [/([?&][^=\s&#"'<>]+=)[^\s&#"'<>]+/gi, '$1[hidden]'],
  [/([\w.-]*(?:api[_-]?key|token|password|passwd|passkey|authkey|secret|cookie|session)["']?\s*[=:]\s*["']?)[^\s&"'<>,;]+/gi, '$1[hidden]'],
  [/\b((?:bearer|basic)\s+)[\w.~+/=-]+/gi, '$1[hidden]'],
  [/(:[/][/])[^/\s@"'<>]+@/gi, '$1[hidden]@'],
  [/\b(?=[a-z_-]*[0-9])[a-z0-9_-]{20,}/gi, '[hidden]'],
];

export const scrub = (text) => RULES.reduce((t, [look, put]) => t.replace(look, put), text);

// scrubAll does it for every text in a value.
export function scrubAll(v) {
  if (typeof v === 'string') return scrub(v);
  if (Array.isArray(v)) return v.map(scrubAll);
  if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, scrubAll(x)]));
  return v;
}
