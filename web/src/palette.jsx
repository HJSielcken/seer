// Search (Ctrl+K) and the command palette (Ctrl+Shift+K). One dialog with two
// modes: typing ">" in search switches to commands, which also covers
// browsers that keep Ctrl+Shift+K for themselves.
import { Fragment } from 'preact';
import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { api } from './api.js';
import { allCommands } from './commands.js';
import { Badge, Thumb, recommendedTitle, typeName } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';

export const mac = /Mac|iPhone|iPad/.test(navigator.platform);
export const keys = { search: mac ? '⌘K' : 'Ctrl K', command: mac ? '⌘⇧K' : 'Ctrl ⇧ K' };

let setOpen = () => {};
export const openPalette = (mode = 'search') => setOpen(mode);

export function PaletteHost(props) {
  const [mode, setMode] = useState(null);
  const [n, setN] = useState(0); // a new key per opening clears the text
  useEffect(() => {
    setOpen = (m) => { setMode(m); setN((x) => x + 1); };
    const on = (e) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.key.toLowerCase() !== 'k') return;
      // A question on screen comes first.
      if (document.querySelector('dialog[open]:not(.palette)')) return;
      e.preventDefault();
      const want = e.shiftKey ? 'command' : 'search';
      setMode((cur) => (cur === want ? null : want));
      setN((x) => x + 1);
    };
    addEventListener('keydown', on);
    return () => removeEventListener('keydown', on);
  }, []);
  if (!mode) return null;
  return (
    <Modal label={mode === 'command' ? 'Commands' : 'Search'} class="palette" onClose={() => setMode(null)}>
      <Palette key={n} mode={mode} setMode={setMode} close={() => setMode(null)} {...props} />
    </Modal>
  );
}

// match ranks text against every word typed; 0 means no match.
function match(q, label, words = '') {
  if (!q) return 1;
  const l = label.toLowerCase();
  const all = `${l} ${words.toLowerCase()}`;
  if (!q.split(/\s+/).every((w) => all.includes(w))) return 0;
  return l.startsWith(q) ? 4 : l.includes(q) ? 3 : 2;
}

function Palette({ mode, setMode, close, ...ctx }) {
  const [text, setText] = useState('');
  const [sel, setSel] = useState(0);
  const [library, setLibrary] = useState([]);
  const [recommended, setRecommended] = useState(null);
  const [hits, setHits] = useState({ q: '', list: [], error: null });
  const listRef = useRef();
  const q = text.trim().toLowerCase();
  const search = mode === 'search';
  const commands = useMemo(() => allCommands(ctx), []);

  useEffect(() => { api.get('/library').then((l) => setLibrary(l || []), () => {}); }, []);
  useEffect(() => { if (search && !recommended) api.get('/discover/recommended').then(setRecommended, () => {}); }, [search]);
  useEffect(() => {
    if (!search || !q) return;
    let live = true;
    const t = setTimeout(() => api.get(`/discover/search?q=${encodeURIComponent(q)}`).then(
      (r) => live && setHits({ q, list: r.results || [], error: null }),
      (error) => live && setHits({ q, list: [], error }),
    ), 250);
    return () => { live = false; clearTimeout(t); };
  }, [q, search]);

  const go = (hash) => () => { location.hash = hash; };
  let items;
  if (search) {
    const mine = q ? library.map((m) => [match(q, m.title, m.originalTitle), m]).filter(([s]) => s)
      .sort((a, b) => b[0] - a[0]).slice(0, 6).map(([, m]) => m) : [];
    const known = new Set(mine.map((m) => m.type + m.tmdbId));
    items = [
      ...(q ? [] : recommended?.results || []).slice(0, 6)
        .map((r) => ({ group: recommendedTitle(recommended), key: 'r' + r.type + r.tmdbId, title: r, run: go(`#/tmdb/${r.type}/${r.tmdbId}`) })),
      ...mine.map((m) => ({ group: 'In your library', key: 'm' + m.id, title: m, run: go(`#/media/${m.id}`) })),
      ...(q ? hits.list : []).filter((r) => !known.has(r.type + r.tmdbId)).slice(0, 8)
        .map((r) => ({ group: 'Everything else', key: r.type + r.tmdbId, title: r, run: go(`#/tmdb/${r.type}/${r.tmdbId}`) })),
      q && { group: 'More', key: 'all', label: `All results for “${text.trim()}”`, icon: 'search', run: go(`#/search?q=${encodeURIComponent(text.trim())}`) },
    ].filter(Boolean);
  } else {
    items = commands.map((c) => [match(q, c.label, c.words), c]).filter(([s]) => s);
    if (q) items.sort((a, b) => b[0] - a[0]);
    items = items.map(([, c]) => ({ ...c, key: c.group + c.label, group: q ? null : c.group, tail: q ? c.group : null }));
  }
  const at = Math.min(sel, Math.max(items.length - 1, 0));
  const loading = search && q && hits.q !== q;

  useEffect(() => { listRef.current?.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'nearest' }); }, [at, items.length]);

  const run = async (it) => {
    if (!it) return;
    close();
    try { await it.run(); } catch (e) { toast(e.message, true); }
  };
  const onInput = (e) => {
    const v = e.currentTarget.value;
    setSel(0);
    if (search && v.startsWith('>')) { setMode('command'); setText(v.slice(1).trimStart()); } else setText(v);
  };
  const onKey = (e) => {
    if (e.isComposing) return;
    const n = items.length;
    if (e.key === 'ArrowDown' && n) { e.preventDefault(); setSel((at + 1) % n); }
    else if (e.key === 'ArrowUp' && n) { e.preventDefault(); setSel((at - 1 + n) % n); }
    else if (e.key === 'Enter') { e.preventDefault(); run(items[at]); }
    else if (e.key === 'Backspace' && !search && !text) { e.preventDefault(); setMode('search'); }
  };

  return (
    <>
      <div class="palette-field">
        <Icon name={search ? 'search' : 'terminal'} size={26} width={2.4} />
        <input autofocus role="combobox" aria-expanded="true" aria-controls="palette-list" aria-activedescendant={items[at] ? `pal-${at}` : undefined}
          aria-label={search ? 'Search movies and series' : 'Find a command'} placeholder={search ? 'Search movies and series' : 'What do you want to do?'}
          value={text} onInput={onInput} onKeyDown={onKey} autocomplete="off" spellcheck={false} />
        <button class="icon plain" aria-label="Close" onClick={close}><Icon name="x" /></button>
      </div>
      <ul id="palette-list" role="listbox" aria-label={search ? 'Results' : 'Commands'} ref={listRef}>
        {items.map((it, i) => (
          <Fragment key={it.key}>
            {it.group && it.group !== items[i - 1]?.group && <li role="presentation" class="palette-group">{it.group}</li>}
            <li id={`pal-${i}`} role="option" aria-selected={i === at} onMouseMove={() => i !== at && setSel(i)} onClick={() => run(it)}>
              {it.title ? (
                <>
                  <Thumb path={it.title.posterPath} />
                  <span class="grow"><strong>{it.title.title}</strong><span class="muted small">{[it.title.year, typeName(it.title.type)].filter(Boolean).join(' · ')}</span></span>
                  <Badge status={it.title.status} />
                </>
              ) : <><Icon name={it.icon} /><span class="grow"><strong>{it.label}</strong></span>{it.tail && <span class="muted small">{it.tail}</span>}</>}
            </li>
          </Fragment>
        ))}
        {search && !q && <li role="presentation" class="palette-note muted">Type a title. Your library comes first, then everything on TMDB.</li>}
        {loading && <li role="presentation" class="palette-note muted">Searching…</li>}
        {search && q && !loading && hits.error && <li role="presentation" class="palette-note bad">{hits.error.message}</li>}
        {!search && !items.length && <li role="presentation" class="palette-note muted">No command matches that.</li>}
      </ul>
      <div class="palette-foot small">
        <button class="link" onClick={() => { setMode(search ? 'command' : 'search'); setSel(0); setText(''); }}>
          {search ? 'Commands' : 'Search titles'} <kbd>{search ? keys.command : keys.search}</kbd>
        </button>
        <span class="hints"><kbd>↑</kbd><kbd>↓</kbd> move <kbd>Enter</kbd> open <kbd>Esc</kbd> close</span>
      </div>
    </>
  );
}
