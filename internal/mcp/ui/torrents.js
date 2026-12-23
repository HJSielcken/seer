// What is in qBittorrent. One opens to its files.
const states = {
  downloading: 'Downloading', forcedDL: 'Downloading', metaDL: 'Finding details', stalledDL: 'Stalled', queuedDL: 'Queued', checkingDL: 'Checking', allocating: 'Making room',
  pausedDL: 'Paused', stoppedDL: 'Paused', uploading: 'Seeding', forcedUP: 'Seeding', stalledUP: 'Seeding', queuedUP: 'Done', checkingUP: 'Checking', pausedUP: 'Done', stoppedUP: 'Done',
  moving: 'Moving', error: 'Error', missingFiles: 'Files missing',
};
const colour = (s) => (['error', 'missingFiles', 'stalledDL'].includes(s) ? 'failed' : /DL$|downloading/.test(s) ? 'downloading' : 'other');

function show(data) {
  const ts = data.torrents || [];
  app.replaceChildren(h('div', { class: 'head' }, h('h1', {}, 'Torrents'), data.total > ts.length ? h('span', { class: 'small muted' }, `${ts.length} of ${data.total}`) : null),
    ...ts.map((t) => {
      const pct = Math.floor(t.progress * 100);
      const files = h('div', { class: 'small' }, h('p', { class: 'tf muted' }, 'Loading.'));
      const el = h('details', { class: 'tor' }, h('summary', {}, h('div', { class: 'grow' }, h('div', { class: 'wrap' }, t.name),
        pct < 100 && h('div', { class: 'bar', role: 'img', 'aria-label': `${pct}%` }, h('i', { width: `${pct}%` })),
        h('div', { class: 'small muted num' }, list(pct < 100 && `${pct}%`, bytes(t.size), t.dlspeed > 0 && `${(t.dlspeed / 1e6).toFixed(1)} MB/s`, pct < 100 ? plural(t.num_seeds, 'seeder') : `ratio ${t.ratio.toFixed(2)}`, t.category, t.added_on > 0 && ago(t.added_on * 1000)))),
      tag(colour(t.state), states[t.state] || t.state)), files);
      el.addEventListener('toggle', async () => {
        if (!el.open || el.dataset.loaded) return;
        el.dataset.loaded = '1';
        try {
          const got = await tool('torrent_files', { hash: t.infohash_v1 || t.hash });
          files.replaceChildren(...got.files.map((f) => h('div', { class: 'tf wrap' }, f.name, h('div', { class: 'muted num' }, list(bytes(f.size), f.priority === 0 ? 'skipped' : `${Math.floor(f.progress * 100)}%`, f.kind)))));
        } catch (e) {
          delete el.dataset.loaded;
          files.replaceChildren(h('p', { class: 'tf bad' }, e.message));
        }
      });
      return el;
    }), ts.length ? '' : h('p', { class: 'empty' }, 'No torrents.'));
}
start(show);
