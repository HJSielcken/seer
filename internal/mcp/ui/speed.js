// How fast the indexers are.
const secs = (s) => `${s < 10 ? s.toFixed(1) : Math.round(s)} s`;

function show(data) {
  const speeds = data.indexers || [];
  const most = Math.max(1, ...speeds.map((i) => i.p90));
  app.replaceChildren(h('div', { class: 'head' }, h('h1', {}, 'Search performance'), h('span', { class: 'small muted' }, `${data.total} ${data.total === 1 ? 'search' : 'searches'}`)),
    speeds.length ? h('p', { class: 'small muted' }, 'The bar is what is usual, the line what 9 in 10 stay within.') : h('p', { class: 'empty' }, 'No searches since seer started.'),
    ...speeds.map((i) => h('div', { class: 'sp' }, h('div', { class: 'row' }, h('strong', {}, i.name), h('span', { class: 'num' }, `usually ${secs(i.median)}`)),
      h('div', { class: 'bar', role: 'img', 'aria-label': `usually ${secs(i.median)}, 9 in 10 within ${secs(i.p90)}` }, h('i', { width: `${(100 * i.median) / most}%` }), h('b', { width: `${(100 * i.p90) / most}%` })),
      h('div', { class: 'small muted num' }, list(`9 in 10 within ${secs(i.p90)}`, `slowest ${secs(i.slowest)}`, plural(i.queries, 'query', 'queries'), i.empty > 0 && `${i.empty} found nothing`, i.flareSolverrPages > 0 && `usually ${secs(i.flareSolverrMedian)} in FlareSolverr`)),
      i.failed > 0 && h('div', { class: 'small bad' }, `${i.failed} failed`))),
    data.searches?.length ? h('h2', {}, data.slowest ? 'Slowest searches' : 'Last searches') : '',
    ...(data.searches || []).map((s) => h('details', {}, h('summary', {}, h('span', { class: 'grow wrap' }, s.for), h('span', { class: 'small muted num' }, list(`${s.found} found`, secs(s.seconds)))),
      s.indexers.map((i) => h('div', { class: 'small wrap' }, list(i.name, secs(i.seconds), `${i.found} found`, i.asked, i.flareSolverrPages > 0 && `${secs(i.flareSolverrSeconds)} in FlareSolverr`), i.error && h('span', { class: 'bad' }, ` ${i.error}`))))));
}
start(show);
