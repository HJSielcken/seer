// Movies and series as posters: search results, popular and related titles,
// and the library.
const FIRST = 12;

function show(data) {
  const titles = data.titles || [];
  const grid = h('div', { class: 'grid' });
  const total = data.total || titles.length;
  let open = null;
  const close = () => { open?.panel.remove(); open?.item.removeAttribute('data-open'); open = null; };

  const item = (t) => {
    const el = h('div', { class: 'title' });
    // Whether seer has or looks for it.
    const here = () => t.status && t.status !== 'unmonitored';
    const add = async (more) => {
      const now = (await tool('add_title', { type: t.type, tmdbId: t.tmdbId, ...more })).titles[0];
      t.mediaId = now.mediaId; t.status = now.status; t.episodes = now.episodes;
      const was = open?.item === el;
      close(); draw();
      if (was) expand('Added. seer looks for it now.');
    };
    const expand = (news) => {
      const again = open?.item === el;
      close();
      if (again && !news) return;
      const acts = h('div', { class: 'acts' });
      if (t.type === 'tv') {
        if (!here() || t.status === 'partial') {
          acts.append(button('Every season', () => add({ monitor: 'all' }), 'primary'), button('First season', () => add({ monitor: 'first' })),
            button('Latest season', () => add({ monitor: 'latest' })), button('New episodes', () => add({ monitor: 'future' })));
        }
      } else {
        if (!here()) acts.append(button('Download', () => add(), 'primary'));
        if (t.status !== 'available') acts.append(button('Pick a download', () => say(`Search downloads for ${idOf(t)}`)));
      }
      if (t.mediaId) acts.append(button('Details', () => say(`Show me ${idOf(t)} in seer`)));
      acts.append(button('More like this', () => say(`Show titles related to ${idOf(t)}`)));
      const panel = h('div', { class: 'card more' }, h('h1', {}, named(t)),
        h('p', { class: 'small muted' }, list(t.type === 'tv' ? 'Series' : 'Movie', t.rating > 0 && `${t.rating.toFixed(1)} out of 10`, t.status && labels[t.status], t.episodes && `${t.episodes} episodes`, t.note)),
        t.overview && h('p', {}, t.overview), acts, news && said(news));
      // Under the row the poster is in.
      let last = el;
      while (last.nextElementSibling && last.nextElementSibling.offsetTop === el.offsetTop) last = last.nextElementSibling;
      last.after(panel);
      el.setAttribute('data-open', '');
      open = { item: el, panel };
      panel.scrollIntoView?.({ block: 'nearest' });
    };
    const draw = () => {
      const art = poster(t.posterPath, t.title);
      if (t.status) art.append(tag(t.status));
      const about = h('button', { type: 'button', 'aria-label': `About ${named(t)}` }, art, h('strong', {}, t.title), h('span', { class: 'small muted' }, list(t.year, t.type === 'tv' ? 'Series' : '', t.note)));
      about.addEventListener('click', () => expand());
      el.replaceChildren(about);
      if (!here()) el.append(h('div', { class: 'acts' }, button('Download', () => (t.type === 'tv' ? expand() : add()), 'primary', `Download ${named(t)}`)));
    };
    draw();
    return el;
  };

  app.replaceChildren(h('div', { class: 'head' }, h('h1', {}, data.heading || 'Titles'), total > titles.length ? h('span', { class: 'small muted' }, `${titles.length} of ${total}`) : null), grid);
  if (data.done) app.append(said(data.done));
  if (!titles.length) grid.replaceWith(h('p', { class: 'empty' }, 'Nothing found.'));
  grid.append(...titles.slice(0, FIRST).map(item));
  if (titles.length > FIRST) {
    const rest = h('div', { class: 'acts' });
    rest.append(button(`Show ${titles.length - FIRST} more`, () => { grid.append(...titles.slice(FIRST).map(item)); rest.remove(); }));
    app.append(rest);
  }
  // Other rows after a turn of the phone.
  let width = innerWidth;
  addEventListener('resize', () => { if (innerWidth !== width) { width = innerWidth; close(); } });
}
start(show);
