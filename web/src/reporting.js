// Reports errors of the web app to Sentry, when the server has an address for
// it (SEER_SENTRY_DSN). Without one Sentry isn't even loaded.
let early = [];
const keep = (e) => { if (early.length < 10) early.push(e.reason ?? e.error ?? e.message); };
const events = ['error', 'unhandledrejection'];
events.forEach((t) => addEventListener(t, keep));

let asked = false;

// reportTo starts it, with what went wrong before the address was known.
export async function reportTo(dsn) {
  if (asked) return;
  asked = true;
  try {
    if (dsn) (await import('./sentry.js')).start(dsn, () => early);
  } catch { /* an ad blocker, or no connection: seer works without */ }
  events.forEach((t) => removeEventListener(t, keep));
  early = [];
}
