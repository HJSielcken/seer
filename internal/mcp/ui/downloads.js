// Downloads, which keep themselves up to date.
function show(data) {
  const ds = data.downloads || [];
  const box = h('div', { class: 'stack' });
  app.replaceChildren(h('div', { class: 'head' }, h('h1', {}, ds.length === 1 ? 'Download' : 'Downloads'), data.total > ds.length ? h('span', { class: 'small muted' }, `${ds.length} of ${data.total}`) : null),
    data.trouble ? h('p', { class: 'bad wrap' }, data.trouble) : '', ds.length ? box : h('p', { class: 'empty' }, 'Nothing is downloading.'));
  if (ds.length) follow(box, ds, ds.map((d) => d.id));
}
start(show);
