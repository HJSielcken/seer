// How seer and what it works with are doing.
function show(data) {
  const line = (ok, name, detail, unknown) => h('div', { class: 'line' }, h('span', { class: `tag ${unknown ? '' : ok ? 'available' : 'failed'}` }, unknown ? 'Not used' : ok ? 'Works' : 'Broken'),
    h('div', { class: 'grow' }, h('strong', {}, name), detail && h('div', { class: 'small muted wrap' }, detail)));
  app.replaceChildren(
    h('div', { class: 'head' }, h('h1', {}, 'seer'), h('span', { class: 'small muted' }, list(`version ${data.version}`, `started ${ago(data.started)}`))),
    ...(data.outages || []).map((o) => h('div', { class: 'alarm wrap' }, h('strong', {}, `${o.name}, since ${ago(o.since)}`), h('div', { class: 'small' }, o.detail))),
    h('div', { class: 'cols' },
      h('div', {}, h('h2', {}, 'Services'), (data.checks || []).map((c) => line(c.ok, c.name, c.problem || c.detail))),
      h('div', {}, h('h2', {}, 'Indexers'), (data.indexers || []).map((i) => line(i.status === 'ok', i.name,
        i.status === 'failing' ? i.trouble || i.lastError : i.lastOk && list(`${i.lastResults} found in ${i.lastDuration}`, ago(i.lastOk)), i.status === 'unknown')))),
    h('h2', {}, 'Disks'),
    ...(data.disks || []).map((d) => h('div', { class: `disk${d.low ? ' low' : ''}` }, h('div', { class: 'wrap' }, d.path),
      d.error ? h('div', { class: 'small bad' }, d.error) : [h('div', { class: 'bar', role: 'img', 'aria-label': `${bytes(d.free)} free` }, h('i', { width: `${d.total ? 100 - (100 * d.free) / d.total : 0}%` })),
        h('div', { class: 'small muted num' }, `${bytes(d.free)} free of ${bytes(d.total)}${d.low ? ', which is too little' : ''}`)])));
}
start(show);
