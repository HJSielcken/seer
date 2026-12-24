// Loaded by reporting.js, only when errors are reported.
import {
  init, captureException, breadcrumbsIntegration, browserApiErrorsIntegration, dedupeIntegration, eventFiltersIntegration,
  functionToStringIntegration, globalHandlersIntegration, httpContextIntegration, linkedErrorsIntegration,
} from '@sentry/browser';
import { ApiError } from './api.js';
import { scrub, scrubAll } from './scrub.js';

// What the server says no to, a lost connection and a video that was stopped
// while it started are no mistakes of the web app.
const expected = (e) => e instanceof ApiError || e?.name === 'AbortError'
  || (e instanceof TypeError && /failed to fetch|load failed|networkerror|network error/i.test(e.message));

export function start(dsn, early) {
  init({
    dsn,
    environment: 'web',
    release: `seer-web@${import.meta.env.VITE_VERSION || 'dev'}`,
    // Only errors, and nothing about who it was: no visits, clicks, console,
    // or bodies, headers and cookies of calls.
    defaultIntegrations: false,
    integrations: [
      eventFiltersIntegration(), functionToStringIntegration(), browserApiErrorsIntegration(), globalHandlersIntegration(),
      linkedErrorsIntegration(), dedupeIntegration(), httpContextIntegration(),
      breadcrumbsIntegration({ console: false, dom: false }),
    ],
    dataCollection: { userInfo: false, cookies: false, httpHeaders: false, httpBodies: [], urlQueryParams: false, stackFrameVariables: false },
    beforeBreadcrumb: scrubAll,
    beforeSend(event, hint) {
      if (expected(hint.originalException)) return null;
      delete event.user;
      // Sentry leaves out what is after the #, which is the page.
      event.tags = { ...event.tags, page: scrub(location.hash.slice(1).split('?')[0] || '/') };
      if (event.message) event.message = scrub(event.message);
      event.exception?.values?.forEach((x) => { if (x.value) x.value = scrub(x.value); });
      for (const k of ['breadcrumbs', 'request', 'extra']) if (event[k]) event[k] = scrubAll(event[k]);
      return event;
    },
  });
  early().forEach((e) => captureException(e, { mechanism: { type: 'early', handled: false } }));
}
