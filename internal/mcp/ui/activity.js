// What seer did, day by day.
const kinds = {
  requested: 'Requested', approved: 'Approved', declined: 'Declined', withdrawn: 'Withdrawn', grabbed: 'Download started', imported: 'Ready', upgraded: 'New version',
  subtitle: 'Subtitle added', failed: 'Download failed', removed: 'Torrent gone', cancelled: 'Cancelled', deleted: 'Removed', waiting: 'Waiting for disk space', moved: 'Moved',
  broken: 'Something broke', solved: 'Works again', problem: 'Problem reported', answered: 'Problem answered',
};
const colour = { imported: 'available', upgraded: 'available', solved: 'available', grabbed: 'downloading', failed: 'failed', broken: 'failed', declined: 'failed', removed: 'failed' };
const dayOf = (t) => new Date(t).toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' });

function show(data) {
  const box = h('div', {});
  let last = '';
  const add = (events) => {
    for (const e of events) {
      if (dayOf(e.at) !== last) box.append(h('h2', { class: 'day' }, last = dayOf(e.at)));
      const d = e.download;
      box.append(h('div', { class: 'ev' }, poster(e.posterPath, '', 'w92'),
        h('div', { class: 'grow small' }, h('strong', { class: 'wrap' }, e.title), h('div', { class: 'muted wrap' }, e.release ? e.release.name : e.detail),
          h('div', { class: 'num' }, list(new Date(e.at).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }), d?.indexer, d?.size > 0 && bytes(d.size), d?.blocked && 'blocked')),
          e.kind === 'failed' && (d?.error || e.release?.note) ? h('div', { class: 'bad wrap' }, d?.error || e.release.note) : null),
        tag(colour[e.kind] || 'other', kinds[e.kind] || e.kind)));
    }
  };
  const events = data.history || [];
  add(events);
  app.replaceChildren(h('div', { class: 'head' }, h('h1', {}, 'Activity')), events.length ? box : h('p', { class: 'empty' }, 'Nothing happened yet.'));
  if (events.length) {
    let offset = (data.offset || 0) + events.length;
    const acts = h('div', { class: 'acts' });
    acts.append(button('Show older', async () => {
      const more = (await tool('history', { offset, ...(data.mediaId ? { mediaId: data.mediaId } : {}), ...(asked.kinds ? { kinds: asked.kinds } : {}) })).history || [];
      offset += more.length;
      add(more);
      if (!more.length) acts.replaceChildren(h('span', { class: 'muted' }, 'That was everything.'));
    }));
    app.append(acts);
  }
}
let asked = {};
chat.on('ui/notifications/tool-input', (p) => { asked = p.arguments || {}; });
start(show);
