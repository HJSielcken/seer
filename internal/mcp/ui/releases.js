// What the indexers have for a title, to pick one.
const FIRST = 5;

function show(data) {
  const t = data.title;
  const all = data.releases || [];
  const swap = h('input', { type: 'checkbox' });
  const cards = h('div', { class: 'stack' });
  let only = '';

  const release = (r, best) => {
    const i = r.reads || {};
    const box = h('div', { class: 'stack' });
    const el = h('div', { class: `card rel${best ? ' top' : ''}` },
      h('div', { class: 'what' }, h('b', {}, r.resolution || 'Unknown quality'), h('span', {}, list(sources[i.source] || i.source, i.codec, i.proper && 'Proper')),
        best && h('span', { class: 'tag best' }, 'Best match'), r.rejected?.length ? h('span', { class: 'tag failed' }, 'Rejected') : null),
      h('div', { class: 'facts num' }, list(r.size > 0 ? bytes(r.size) : 'Unknown size', plural(r.seeders, 'seeder'), r.indexer, r.score ? `score ${r.score}` : '')),
      h('div', { class: 'small muted wrap' }, r.name),
      r.rejected?.length ? h('div', { class: 'small bad' }, `Why: ${r.rejected.join(', ')}`) : null);
    const acts = h('div', { class: 'acts' }, button(r.rejected?.length ? 'Download anyway' : 'Download', async () => {
      const got = await tool('start_download', { ref: r.ref, replace: data.filesNow > 0 && swap.checked });
      acts.replaceWith(box);
      follow(box, got.downloads, got.downloads.map((d) => d.id));
    }, best ? 'primary' : '', `Download ${r.name}`));
    el.append(acts);
    return el;
  };

  const draw = () => {
    const some = all.filter((r) => !only || r.resolution === only);
    const good = some.filter((r) => !r.rejected?.length);
    const poor = some.filter((r) => r.rejected?.length);
    cards.replaceChildren(...good.slice(0, FIRST).map((r) => release(r, r === all.find((o) => !o.rejected?.length))));
    if (good.length > FIRST) {
      const more = button(`Show ${good.length - FIRST} more`, () => more.replaceWith(...good.slice(FIRST).map((r) => release(r))));
      cards.append(more);
    }
    if (!good.length) cards.append(h('p', { class: 'empty' }, poor.length ? 'Nothing that seer would pick itself.' : 'Nothing found.'));
    if (poor.length) cards.append(h('details', { open: !good.length }, h('summary', {}, `${poor.length} rejected`), h('div', { class: 'stack' }, poor.map((r) => release(r)))));
  };

  const qualities = [...new Set(all.map((r) => r.resolution).filter(Boolean))].sort((a, b) => parseInt(b, 10) - parseInt(a, 10));
  const chips = h('div', { class: 'chips', role: 'group', 'aria-label': 'Quality' });
  const pick = (q) => { only = q; for (const c of chips.children) c.setAttribute('aria-pressed', c.dataset.q === q); draw(); };
  for (const q of ['', ...qualities]) {
    const c = h('button', { type: 'button', class: 'chip', 'aria-pressed': String(q === ''), 'data-q': q }, q || 'All');
    c.addEventListener('click', () => pick(q));
    chips.append(c);
  }

  const sites = data.indexers || [];
  const broken = sites.filter((s) => s.error).length;
  app.replaceChildren(
    h('div', { class: 'head' }, h('h1', {}, `Downloads for ${named(t)}`)),
    data.season ? h('p', { class: 'muted chips' }, part(data.season, data.episode ? [data.episode] : [])) : '',
    qualities.length > 1 ? chips : '',
    data.filesNow > 0 ? h('label', { class: 'swap' }, swap, data.filesNow > 1 ? `Replace the ${data.filesNow} files there are now` : 'Replace the file there is now') : '',
    cards,
    h('details', { class: 'sites', open: broken > 0 && !all.length }, h('summary', {}, list(`${data.total} found on ${plural(sites.length, 'site')}`, broken > 0 && `${broken} with trouble`)),
      sites.map((s) => {
        const solved = s.queries.flatMap((q) => q.flareSolverr || []);
        return h('div', { class: 'site' }, h('strong', {}, s.name), h('span', { class: 'num small' }, list(`${s.found} found`, `${s.seconds} s`, solved.length > 0 && `${plural(solved.length, 'page')} through FlareSolverr`)),
          s.error && h('span', { class: 'small bad wrap' }, s.error));
      })));
  draw();
}
start(show);
