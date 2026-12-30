// The subtitles of a file: all of them, and what one says with what is in it
// for the hearing-impaired.
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch, useSearch } from './hooks.js';
import { Error, SearchStatus, Site, Spinner, Switch } from './components.jsx';
import { fill, strings } from './strings.js';
import { ask, Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { languageName, plural, sourceName } from './format.js';
import { subtitleSources } from './playing.js';

// Formatting like <i> only distracts here.
const plain = (text) => text.replace(/<\/?[a-z][^>\n]*>|\{\\[^}\n]*\}/gi, '');

// subtitleURL is the address of one subtitle of a file, or of an action on it.
const subtitleURL = (f, key, action = '') => `${baseOf(f)}/subtitle${action && `/${action}`}?key=${encodeURIComponent(key)}`;

// baseOf is the address of a file, or of a torrent that comes in (f.stream).
const baseOf = (f) => (f.stream ? `/streams/${f.stream}` : `/files/${f.id}`);

const words = strings.subtitles;

// Cue is one line. With onKeep its change can be ticked off to keep it as it is.
function Cue({ c, kept, onKeep }) {
  const time = c.start.split(',')[0];
  return (
    <div class="cue">
      {c.parts && onKeep
        ? <label class="check" title={words.untickHint}><input type="checkbox" checked={!kept} onChange={onKeep} aria-label={fill(words.changeAt, { time })} /><time>{time}</time></label>
        : <time>{time}</time>}
      {!c.parts || kept ? <p>{plain(c.text)}</p> : (
        <>
          <p>{c.parts.map((p, i) => (p.removed ? <del key={i}>{plain(p.text)}</del> : plain(p.text)))}</p>
          <p class={`after ${c.clean ? '' : 'muted'}`}>{plain(c.clean || '') || words.nothingLeft}</p>
        </>
      )}
    </div>
  );
}

// lineOf says what is in a subtitle, as SubtitleView.line in core/model does.
function lineOf(v) {
  const lines = plural(v.cues.length, 'line');
  if (v.edited) return fill(words.changed, { n: v.tagged, lines }) + (v.retimed ? ` ${fill(words.retimed, { lines: plural(v.retimed, 'line') })}` : '');
  if (!v.tagged) return !v.live ? words.noTags : v.cleaned ? words.tagsRemoved : words.noTagsYet;
  return fill(v.cleaned ? words.cleaned : v.tagged === 1 ? words.oneTag : words.tags, { n: v.tagged, lines });
}

// SubtitleView shows the lines with tags struck out and what is left of them,
// and switches between the original and the cleaned or edited version. onChanged gets the
// key of the cleaned one, or nothing for the original.
export function SubtitleView({ f, item, onChanged, onClose }) {
  const title = item.lang ? fill(words.of, { language: languageName(item.lang) }) : words.title;
  const { data, error, loading, reload } = useFetch(subtitleURL(f, item.key), 0, { fresh: true });
  const [keep, setKeep] = useState([]); // indexes of lines to leave as they are
  const [changes, setChanges] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  useEffect(() => {
    if (!data?.reading) return;
    const t = setTimeout(reload, 1000);
    return () => clearTimeout(t);
  }, [data]);
  const change = async (what, done) => {
    setBusy(true); setErr(null);
    try { const now = await api.post(subtitleURL(f, item.key, what), { keep }); toast(done); onChanged?.(now?.key); onClose(); } catch (e) { setErr(e); setBusy(false); }
  };
  const ready = data && !data.reading;
  const all = !ready ? [] : data.cues.map((c, i) => ({ ...c, i }));
  const cues = !changes || !data?.tagged ? all : all.filter((c) => c.parts);
  const toggle = (i) => setKeep(keep.includes(i) ? keep.filter((x) => x !== i) : [...keep, i]);
  return (
    <Modal title={title} about={data?.name || f.path.split('/').pop()} class="picker" onClose={onClose}>
      <Error error={error || err} />
      {ready && (
        <div class="picker-bar">
          <p>{[lineOf(data), data.tagged > 0 && !data.cleaned && (keep.length ? fill(words.keeping, { n: keep.length }) : words.untick), data.live && words.later].filter(Boolean).join(' ')}</p>
          {data.tagged > 0 && <Switch label={words.onlyChanges} checked={changes} onChange={setChanges} />}
        </div>
      )}
      <div class="picker-list">
        {loading && <Spinner />}
        {data?.reading && <><Spinner /><p class="muted">{data.progress > 0 ? fill(words.readingPct, { pct: Math.round(data.progress * 100) }) : words.reading}</p></>}
        {cues.map((c) => <Cue key={c.i} c={c} kept={keep.includes(c.i)} onKeep={data.cleaned ? null : () => toggle(c.i)} />)}
      </div>
      {ready && (data.tagged > 0 || data.edited || data.live) && (
        <div class="picker-foot">
          {data.cleaned
            ? <button disabled={busy} onClick={() => change('restore', words.restored)}>{words.restore}</button>
            : <button class="primary" disabled={busy || (!data.live && keep.length === data.tagged)} onClick={() => change('clean', words.tagsRemoved)}>{words.removeTags}</button>}
        </div>
      )}
    </Modal>
  );
}

// The languages to choose from, next to the ones in Settings.
export const allLanguages = ['ar', 'bg', 'bn', 'bs', 'ca', 'cs', 'da', 'de', 'el', 'en', 'es', 'et', 'eu', 'fa', 'fi', 'fr', 'gl', 'he', 'hi', 'hr',
  'hu', 'id', 'is', 'it', 'ja', 'ka', 'ko', 'lt', 'lv', 'mk', 'ms', 'nl', 'no', 'pl', 'pt-br', 'pt-pt', 'ro', 'ru', 'sk', 'sl', 'sq', 'sr',
  'sv', 'ta', 'te', 'th', 'tl', 'tr', 'uk', 'ur', 'vi', 'zh-cn', 'zh-tw'];

function LanguageSelect({ value, wanted, onChange }) {
  const option = (l) => <option key={l} value={l}>{languageName(l)}</option>;
  const others = allLanguages.filter((l) => !wanted.includes(l)).sort((a, b) => languageName(a).localeCompare(languageName(b)));
  return (
    <select aria-label={words.language} value={value} onChange={(e) => onChange(e.currentTarget.value)}>
      {wanted.length > 0 && <optgroup label="Your languages">{wanted.map(option)}</optgroup>}
      <optgroup label="Other languages">{others.map(option)}</optgroup>
    </select>
  );
}

const base64 = (file) => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(r.result.slice(r.result.indexOf(',') + 1));
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

// What the name of a subtitle adds: of a file the label between the name of
// the video and the language, of a track its title.
function labelOf(s, f) {
  if (s.loose) return s.name;
  if (s.source === 'embedded') {
    return /handler|^(subtitles?|text|forced|hi|sdh|cc)$/i.test(s.name) || s.name.toLowerCase() === languageName(s.lang || 'und').toLowerCase() ? '' : s.name;
  }
  const video = f.path.split('/').pop().replace(/\.[^.]+$/, '');
  const words = s.name.slice(video.length).split('.').slice(1, -1);
  return words.filter((w) => !/^(forced|foreign|hi|sdh|cc|cleaned|edited|default)$/i.test(w) && w.toLowerCase() !== s.lang && !/^[a-z]{2,3}(-[a-z]{2,4})?$/i.test(w)).join(' ');
}

const count = (n, one) => `${n.toLocaleString('en')} ${n === 1 ? one : `${one}s`}`;
const nameOf = (s) => (s.lang ? languageName(s.lang) : 'Unknown language');
const sameLanguage = (a, b) => a.split('-')[0] === b.split('-')[0];

function Track({ s, f, busy, onView, onRemove }) {
  const about = (
    <span class="grow">
      <strong>{nameOf(s)}</strong>
      {s.hi && <> <span class="tag" title="For the hearing-impaired">HI</span></>}
      {s.forced && <> <span class="tag" title="Only the lines in another language">Forced</span></>}
      <span class="muted small block wrap">{[subtitleSources[s.source], labelOf(s, f), s.lines > 0 && count(s.lines, 'line'), !s.text && 'Images, not text'].filter(Boolean).join(' · ')}</span>
      {s.loose && <span class="muted small block">Jellyfin doesn't show this file: its name doesn't match the video.</span>}
    </span>
  );
  return (
    <div class={`offer track ${s.source === 'embedded' ? '' : 'own'}`}>
      {s.text ? <button class="offer-head" disabled={busy} onClick={onView}>{about}<Icon name="right" /></button> : <div class="offer-head">{about}</div>}
      {s.source !== 'embedded' && <button class="icon plain" disabled={busy} aria-label={`Delete ${s.name}`} title="Delete" onClick={onRemove}><Icon name="trash" /></button>}
    </div>
  );
}

// Fold is the part of a list that opens when you tap its name.
function Fold({ label, open: first = false, children }) {
  const [open, setOpen] = useState(first);
  return (
    <div class="unfits">
      <button class="unfits-head" aria-expanded={open} onClick={() => setOpen(!open)}>{label}<Icon name={open ? 'open' : 'right'} /></button>
      {open && children}
    </div>
  );
}

// AddOwn asks for the language of your own file, and then for the file.
export function AddOwn({ f, wanted, onDone, onClose }) {
  const [lang, setLang] = useState(wanted[0] || 'en');
  const [err, setErr] = useState(null);
  const input = useRef();
  const [busy, setBusy] = useState(false);
  const chosen = async (e) => {
    const file = e.currentTarget.files[0];
    e.currentTarget.value = ''; // so the same file can be chosen again
    if (!file) return;
    if (file.size > 5e6) { setErr({ message: 'Choose a subtitle file of at most 5 MB.' }); return; }
    setBusy(true); setErr(null);
    try {
      const { key } = await api.post(`${baseOf(f)}/subtitles/${lang}/upload`, { data: await base64(file) });
      toast(fill(words.added, { language: languageName(lang) }));
      onClose(); onDone(key, lang);
    } catch (x) { setErr(x); setBusy(false); }
  };
  return (
    <Modal title={words.addOwn} class="ask" busy={busy} onClose={onClose}>
      <Error error={err} />
      <label class="picker-language">Language<LanguageSelect value={lang} wanted={wanted} onChange={setLang} /></label>
      <input ref={input} type="file" accept=".srt,application/x-subrip,text/plain" hidden onChange={chosen} />
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>Cancel</button>
        <button class="primary" disabled={busy} onClick={() => input.current.click()}>Choose file</button>
      </div>
    </Modal>
  );
}

// ManageTab lists every subtitle of a file, to open, clean or delete, and adds
// your own. Those in languages you don't use are folded away.
function ManageTab({ f, wanted, list: { data, error, loading }, changed, onView }) {
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const act = async (fn) => {
    setBusy(true); setErr(null);
    try { await fn(); changed(); } catch (e) { setErr(e); }
    setBusy(false);
  };
  const remove = async (s) => {
    const block = await ask({ title: `Delete these ${s.lang ? `${nameOf(s)} ` : ''}subtitles?`, text: s.name,
      toggle: s.downloaded && { label: strings.subtitles.blockToo }, options: [{ label: strings.common.delete, value: false, kind: 'delete' }] });
    if (block === null) return;
    act(async () => {
      await api.del(`${subtitleURL(f, s.key)}${block ? '&block=1' : ''}`);
      toast(block ? 'Subtitles deleted and blocked.' : 'Subtitles deleted.');
    });
  };
  const allow = (b) => act(async () => {
    await api.del(subtitleURL(f, b.hash, 'block'));
    toast('Subtitles unblocked.');
  });
  const items = data?.items || [];
  const yours = items.filter((s) => !s.lang || !wanted.length || wanted.some((l) => sameLanguage(l, s.lang)));
  const others = items.filter((s) => !yours.includes(s));
  const track = (s) => <Track key={s.key} s={s} f={f} busy={busy} onView={() => onView(s)} onRemove={() => remove(s)} />;
  return (
    <>
      <Error error={error || err} />
      <div class="picker-list">
        {loading && <Spinner />}
        {data && !items.length && <p class="muted">This file has no subtitles yet.</p>}
        {yours.length > 0 && others.length > 0 && <div class="offers-head"><span class="muted small">Your languages</span></div>}
        {yours.map(track)}
        {others.length > 0 && !yours.length && <p class="muted">No subtitles in your languages yet.</p>}
        {others.length > 0 && <Fold label={`${others.length} in other languages`} open={!yours.length}>{others.map(track)}</Fold>}
        {data?.blocked.length > 0 && (
          <Fold label={`${data.blocked.length} blocked`}>
            {data.blocked.map((b) => (
              <div class="release" key={b.hash}>
                <div>
                  <strong>{nameOf(b)}</strong>
                  <div class="muted small wrap">{[b.provider, b.release || b.name].filter(Boolean).join(' · ')}</div>
                </div>
                <button disabled={busy} onClick={() => allow(b)}>Unblock</button>
              </div>
            ))}
          </Fold>
        )}
      </div>
      <div class="picker-foot"><button disabled={busy} onClick={() => setAdding(true)}><Icon name="plus" size={16} />Add your own .srt</button></div>
      {adding && <AddOwn f={f} wanted={wanted} onDone={changed} onClose={() => setAdding(false)} />}
    </>
  );
}

const keyOf = (s) => `${s.provider} ${s.id}`;
const releasesOf = (s) => s.release.split('\n').filter(Boolean);

// What a subtitle is for, in short. The full names show when it is open.
function madeFor(s) {
  const names = releasesOf(s);
  const source = sourceName(s);
  if (names.length > 1) return [source, `for ${names.length} releases`].filter(Boolean).join(', ');
  if (s.group) return [source, s.group].filter(Boolean).join(', ');
  return names[0]?.length <= 30 ? names[0] : source || names[0] || 'Unknown release';
}

const Tags = ({ s }) => (
  <>
    {s.hearingImpaired && <> <span class="tag" title="For the hearing-impaired. You can take the tags out after downloading.">HI</span></>}
    {s.forced && <> <span class="tag" title="Only the lines in another language">Forced</span></>}
  </>
);
const numbers = (s) => [s.hashMatch && 'Made for this file', s.downloads > 0 && count(s.downloads, 'download')];
const opinions = (s) => [s.trusted && 'Trusted uploader', s.rating > 0 && `★ ${s.rating.toFixed(1)}${s.votes ? ` (${plural(s.votes, 'vote')})` : ''}`].filter(Boolean).join(' · ');

function Get({ s, busy, onChoose }) {
  return <button class="primary" disabled={busy != null} onClick={() => onChoose(s)}><Icon name="activity" size={16} />{busy === keyOf(s) ? 'Downloading…' : 'Download'}</button>;
}

function Best({ s, ...get }) {
  const [all, setAll] = useState(false);
  const names = releasesOf(s);
  return (
    <div class="best">
      <div class="best-head"><b>{Math.floor(s.score)}% match</b><span class="tag have">Best match</span></div>
      <div><strong class="wrap">{madeFor(s)}</strong><Tags s={s} />
        <span class="muted small block"><Site name={s.provider} url={s.pageUrl} />{[...numbers(s), opinions(s)].filter(Boolean).map((x) => ` · ${x}`)}</span></div>
      <div class="best-names muted small">
        {(all ? names : names.slice(0, 1)).map((n) => <span class="wrap" key={n}>{n}</span>)}
        {names.length > 1 && !all && <button type="button" class="link" onClick={() => setAll(true)}>and {names.length - 1} more</button>}
      </div>
      <Get s={s} {...get} />
    </div>
  );
}

function Row({ s, why, open, onToggle, ...get }) {
  return (
    <div class={`offer ${why ? 'unfit' : ''}`}>
      <button class="offer-head" aria-expanded={open} onClick={onToggle}>
        <b>{s.uncertain ? '?' : `${Math.floor(s.score)}%`}</b>
        <span class="grow"><strong class="wrap">{madeFor(s)}</strong><Tags s={s} />
          <span class="muted small block">{[s.provider, ...numbers(s)].filter(Boolean).join(' · ')}</span>
          {why && <span class="bad small block">{why}</span>}</span>
        <Icon name={open ? 'open' : 'right'} />
      </button>
      {open && (
        <div class="offer-more">
          <p class="muted small">{releasesOf(s).map((n) => <span class="wrap block" key={n}>{n}</span>)}
            {opinions(s) && <span class="block">{opinions(s)}</span>}From <Site name={s.provider} url={s.pageUrl} /></p>
          <Get s={s} {...get} />
        </div>
      )}
    </div>
  );
}

// SearchTab lists what the subtitle sites have for a file, as each of them
// answers. The best match is on top, the others are short rows that open.
function SearchTab({ f, first, wanted, canFind, searching, setSearching, onClose, onDone }) {
  const [lang, setLang] = useState(first);
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  const [sort, setSort] = useState('score');
  const [open, setOpen] = useState('');
  const [busy, setBusy] = useState(null);
  const [err, setErr] = useState(null);
  const name = languageName(lang);
  const { data, error, loading } = useSearch(canFind ? `${baseOf(f)}/subtitles/${lang}${q ? `?q=${encodeURIComponent(q)}` : ''}` : null);
  const again = () => { setErr(null); setOpen(''); };
  const search = (words) => { again(); setText(words); setQ(words); setSearching(false); };
  const choose = async (s) => {
    setBusy(keyOf(s)); setErr(null);
    let key;
    try { ({ key } = await api.post(`${baseOf(f)}/subtitles/${lang}`, s)); toast(`${name} subtitles added.`); } catch (e) { setErr(e); setBusy(null); return; }
    const v = await api.get(subtitleURL(f, key)).catch(() => null);
    onDone({ key, lang }, v);
  };
  if (!canFind) {
    return (
      <div class="picker-list"><p>No subtitle site is turned on. {can('manage_settings')
        ? <a href="#/settings/subtitles" onClick={onClose}>Turn one on in Settings</a> : 'Ask your administrator to turn one on.'}</p></div>
    );
  }
  const why = (s) => [s.uncertain && `Maybe another ${f.episode != null ? 'episode' : 'movie'}`, s.machineMade && 'Machine translated', s.blocked && 'Blocked. Downloading it unblocks it.'].filter(Boolean).join('. ');
  const all = data?.subtitles || [];
  const unfit = all.filter(why);
  const [best, ...others] = all.filter((s) => !why(s));
  if (sort === 'downloads') others.sort((a, b) => b.downloads - a.downloads);
  const waiting = data?.waiting || [];
  const failed = (data?.errors || []).map((e) => e.split(': ')[0]);
  const done = data && (!waiting.length || !!error);
  const row = (s) => <Row key={keyOf(s)} s={s} why={why(s)} open={open === keyOf(s)} onToggle={() => setOpen(open === keyOf(s) ? '' : keyOf(s))} busy={busy} onChoose={choose} />;
  const language = <LanguageSelect value={lang} wanted={wanted} onChange={(l) => { again(); setLang(l); }} />;
  return (
    <>
      {searching && (
        <form class="picker-bar release-search" onSubmit={(e) => { e.preventDefault(); search(text.trim()); }}>
          <label for="subtitle-words">Search with other words</label>
          <input id="subtitle-words" type="search" ref={(el) => el && !el.dataset.met && (el.dataset.met = '1', el.focus())} value={text} onInput={(e) => setText(e.currentTarget.value)} />
          <button type="submit">Search</button>
        </form>
      )}
      {q && !searching && (
        <div class="picker-bar"><p class="searched"><span class="wrap">Results for <strong>{q}</strong></span><button type="button" class="link" onClick={() => search('')}>Clear</button></p></div>
      )}
      <div class="picker-bar">
        {data?.sites > 0 && !error ? <SearchStatus sites={data.sites} waiting={waiting} failed={failed}>{language}</SearchStatus>
          : <div class="search-state"><span class="grow">Language</span>{language}</div>}
      </div>
      <div class="picker-list">
        <Error error={error || err} />
        {loading && <div class="release-wait" role="status"><div class="spinner" /><p class="muted">{q ? `Searching for ${q}…` : 'Searching…'}</p></div>}
        {done && failed.length > 0 && (
          <details class="muted small went-wrong"><summary>What went wrong</summary>{data.errors.map((e) => <div class="wrap" key={e}>{e}</div>)}</details>
        )}
        {best && <Best key={keyOf(best)} s={best} busy={busy} onChoose={choose} />}
        {others.length > 0 && (
          <>
            <div class="offers-head"><span class="muted small">{others.length} more</span>
              <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
                <option value="score">Best first</option>
                <option value="downloads">Most downloads</option>
              </select>
            </div>
            {others.map(row)}
          </>
        )}
        {data && !best && (
          <div class="best">
            <h3 class="wrap">{!done ? 'Nothing found yet' : unfit.length ? 'Nothing that surely fits' : q ? `Nothing for ${q}` : `No ${name} subtitles found`}</h3>
            {!done && <span class="muted">Results show up here as soon as a site has them.</span>}
            {done && q && !unfit.length && <span class="muted">Try fewer words.</span>}
            {done && !searching && <button type="button" onClick={() => setSearching(true)}><Icon name="search" size={16} />Search with other words</button>}
          </div>
        )}
        {unfit.length > 0 && <Fold key={done && !best ? 'open' : 'closed'} label={`${unfit.length} that may not fit`} open={done && !best}>{unfit.map(row)}</Fold>}
      </div>
    </>
  );
}

// StreamSubtitles finds one for a torrent that comes in, or takes your own file.
// onAdded gets which one it is, and of a found one also what it says.
export function StreamSubtitles({ f, wanted, canFind, onClose, onAdded }) {
  const [searching, setSearching] = useState(false);
  const [adding, setAdding] = useState(false);
  return (
    <Modal title={words.title} about={f.path} class="picker releases-picker subtitles" onClose={onClose}
      tools={canFind && <button type="button" class="plain" title={strings.releases.otherWords} aria-expanded={searching} onClick={() => setSearching(!searching)}><Icon name="search" size={16} />{strings.releases.search}</button>}>
      <SearchTab f={f} first={wanted[0] || 'en'} wanted={wanted} canFind={canFind} searching={searching} setSearching={setSearching} onClose={onClose} onDone={onAdded} />
      <div class="picker-foot"><button type="button" onClick={() => setAdding(true)}><Icon name="plus" size={16} />{words.addOwn}</button></div>
      {adding && <AddOwn f={f} wanted={wanted} onDone={(key, lang) => onAdded({ key, lang })} onClose={() => setAdding(false)} />}
    </Modal>
  );
}

// Subtitles is the dialog about the subtitles of a file: what is there, and
// what can be found. With find it opens on searching in that language. onAdded
// takes over once one is downloaded, with what it says.
export function Subtitles({ f, find, wanted, canFind, onClose, onAdded, reload }) {
  const list = useFetch(`/files/${f.id}/subtitles`, 0, { fresh: true });
  const [tab, setTab] = useState(find ? 'search' : 'manage');
  const [searching, setSearching] = useState(false);
  const [viewing, setViewing] = useState(null);
  const changed = () => { list.reload(); reload(); };
  const missing = wanted.find((l) => !f.subtitles?.[l] || f.subtitles[l] === 'missing');
  const show = (t) => { setTab(t); setSearching(false); };
  return (
    <Modal title="Subtitles" about={f.path.split('/').pop()} class="picker releases-picker subtitles" onClose={onClose}
      tools={tab === 'search' && canFind && <button type="button" class="plain" title={strings.releases.otherWords} aria-expanded={searching} onClick={() => setSearching(!searching)}><Icon name="search" size={16} />{strings.releases.search}</button>}>
      <div class="picker-bar">
        <div class="seg" role="group" aria-label="Subtitles">
          <button aria-pressed={tab === 'manage'} onClick={() => show('manage')}>Manage</button>
          <button aria-pressed={tab === 'search'} onClick={() => show('search')}>Search</button>
        </div>
      </div>
      {tab === 'manage' ? <ManageTab f={f} wanted={wanted} list={list} changed={changed} onView={setViewing} />
        : <SearchTab f={f} first={find || missing || wanted[0] || 'en'} wanted={wanted} canFind={canFind} searching={searching} setSearching={setSearching} onClose={onClose}
          onDone={(item, v) => {
            changed();
            if (onAdded) { onAdded(item, v); return; }
            show('manage');
            setViewing(v?.hi || v?.cleaned ? item : null); // with hearing-impaired tags, show them right away
          }} />}
      {viewing && <SubtitleView f={f} item={viewing} onClose={() => { setViewing(null); changed(); }} />}
    </Modal>
  );
}
