// One title, with what seer has of it.
function show(data) {
  const t = data.title;
  const seasons = (data.seasons || []).filter((s) => s.season > 0);
  const files = data.files || [];
  const ds = data.downloads || [];
  const busy = ds.filter((d) => busyStates.includes(d.status));
  const lost = files.filter((f) => !f.onDisk).length;
  const acts = h('div', { class: 'acts' });
  const news = h('div', {});
  const missing = t.type === 'tv' ? seasons.some((s) => s.missing?.length) : t.status !== 'available';
  if (!t.mediaId) {
    acts.append(button('Download', async () => { news.replaceChildren(said((await tool('add_title', { type: t.type, tmdbId: t.tmdbId })).done)); acts.remove(); }, 'primary'));
  } else if (data.monitored && missing && !busy.length) {
    acts.append(button('Look again', async () => news.replaceChildren(said((await tool('search_now', { mediaId: t.mediaId })).done)), 'primary'));
  }
  if (t.type === 'movie') acts.append(button('Pick a download', () => say(`Search downloads for ${idOf(t)}`)));
  acts.append(button('More like this', () => say(`Show titles related to ${idOf(t)}`)));

  const dates = data.releaseDates || {};
  const running = h('div', { class: 'stack' });
  app.replaceChildren(
    h('div', { class: 'top' }, poster(t.posterPath, t.title), h('div', { class: 'grow' }, h('h1', {}, named(t)),
      h('p', {}, t.status ? tag(t.status) : h('span', { class: 'tag' }, 'Not in the library')),
      h('p', { class: 'small muted' }, list(data.runtime > 0 && lasts(data.runtime * 60), t.episodes && `${t.episodes} episodes`, dates.cinema && `cinema ${dates.cinema}`, dates.digital && `digital ${dates.digital}`, data.lastSearchAt && `last search ${ago(data.lastSearchAt)}`)),
      t.overview && h('p', { class: 'small' }, t.overview))),
    acts, news);
  if (busy.length) {
    app.append(h('h2', {}, 'Downloading'), running);
    follow(running, busy, busy.map((d) => d.id));
  }
  if (seasons.length) {
    app.append(h('h2', {}, 'Seasons'), ...seasons.map((s) => h('div', { class: 'season' }, h('span', {}, `Season ${s.season}`),
      h('div', { class: 'bar', role: 'img', 'aria-label': `${s.files} of ${s.episodes} episodes` }, h('i', { width: `${s.episodes ? (100 * s.files) / s.episodes : 0}%` })), h('span', { class: 'small num' }, `${s.files} of ${s.episodes}`))));
  }
  if (files.length) {
    app.append(h('details', { open: files.length < 3 || lost > 0 }, h('summary', {}, list(plural(files.length, 'file'), bytes(files.reduce((n, f) => n + f.size, 0)), lost > 0 && `${lost} not on the disk`)),
      files.map((f) => h('div', { class: 'file small' }, h('div', { class: 'wrap' }, f.path),
        h('div', { class: 'muted' }, list(f.resolution, bytes(f.size), f.subtitles && Object.entries(f.subtitles).filter(([, v]) => v !== 'missing').map(([k]) => k).join(', ')), !f.onDisk && h('span', { class: 'bad' }, ' Not on the disk'))))));
  }
}
start(show);
