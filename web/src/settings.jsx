// Settings: an overview of how everything is doing, and a page per section
// (#/settings/{section}). They edit one draft, saved from one bar.
import { createContext } from 'preact';
import { useContext, useEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch, useLanding, useRefresh } from './hooks.js';
import { Check, Error, SaveBar, Skeleton } from './components.jsx';
import { tvLine } from './device.js';
import { useCommands } from './commands.js';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { ArrImport } from './arr.jsx';
import { Backup } from './backup.jsx';
import { Address, Connections } from './claude.jsx';
import { GROUPS, SECTIONS } from './settings-sections.js';
import { allLanguages } from './subtitle.jsx';
import { languageName } from './format.js';
import { fill, strings } from './strings.js';
import { last, limit, place, size, text as sizes } from './size-range.js';

const w = strings.settings;
const f = strings.form;
const Draft = createContext(null); // {s, saved, set, save, dirty}
const Found = createContext(false); // came here through Find a setting
const at = (o, path) => path.split('.').reduce((v, k) => v?.[k], o);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// useSetting binds one value of the draft by its path, e.g. "tmdb.apiKey".
function useSetting(path) {
  const { s, saved, set } = useContext(Draft);
  const value = at(s, path);
  const variable = saved.fromEnv?.[path]; // what is set in .env can't be changed here
  return { value, onChange: (v) => set(path, v), changed: !same(value ?? null, at(saved, path) ?? null), fixed: variable && fill(w.fromEnv, { name: variable }) };
}

// useList is a setting that is a list. What .env puts in it can't be taken out here.
function useList(path) {
  const { saved } = useContext(Draft);
  const { value, ...rest } = useSetting(path);
  const env = saved.listsFromEnv?.[path];
  return { ...rest, list: value || [], kept: (v) => !!env?.items.includes(v), from: (name = (v) => v) => env && fill(w.itemsFromEnv, { items: env.items.map(name).join(', '), name: env.name }) };
}

// ---------------------------------------------------------------- fields

// Tag is one item of a list, with a cross unless it has to stay.
const Tag = ({ name, kept, onRemove }) => (kept ? <span class="tag">{name}</span>
  : <button type="button" aria-label={`Remove ${name}`} title={`Remove ${name}`} onClick={onRemove}>{name}<Icon name="x" size={14} /></button>);

const Hints = ({ of }) => of.filter(Boolean).map((x) => <small key={x} class="muted">{x}</small>);

const Label = ({ children, changed }) => <span class="field-label">{children}{changed && <span class="changed">Changed</span>}</span>;

function Field({ path, label, type = 'text', hint, placeholder, unit }) {
  const { value, onChange, changed, fixed } = useSetting(path);
  // No read-only <input>: a TV opens its keyboard for that too.
  if (fixed) {
    return (
      <div class="field">
        <Label>{label}</Label>
        <span class="fixed wrap">{type === 'password' ? '••••••••' : value}{unit && ` ${unit}`}</span>
        <small class="muted">{fixed}</small>
      </div>
    );
  }
  return (
    <label class="field">
      <Label changed={changed}>{label}</Label>
      <span class="with-unit">
        <input type={type} value={value ?? ''} placeholder={placeholder} autocomplete={type === 'password' ? 'new-password' : 'off'} spellcheck={false}
          min={type === 'number' ? 0 : undefined}
          onInput={(e) => onChange(type === 'number' ? Number(e.currentTarget.value) : e.currentTarget.value)} />
        {unit && <span class="unit">{unit}</span>}
      </span>
      {hint && <small class="muted">{hint}</small>}
    </label>
  );
}

// SizeRange is the smallest and biggest size of one kind of title: a line with
// two handles. Each handle is a range input, for the keys and screen readers;
// the pointer moves the one that is nearest.
function SizeRange({ kind, label, names, minutes, what }) {
  const least = useSetting(`profile.${kind}MinMBPerHour`);
  const most = useSetting(`profile.${kind}MaxMBPerHour`);
  const drag = useRef(null); // {i, x, moving} while a pointer is down
  const inputs = [useRef(null), useRef(null)];
  const at = [place(least.value, false), place(most.value, true)];
  const per = minutes / 60;
  const said = sizes(least.value, most.value, 2);
  const move = (i, to) => {
    const next = limit(to, at[1 - i], i === 1);
    if (next !== at[i]) [least, most][i].onChange(size(next));
    return next;
  };
  const under = (e) => {
    const box = e.currentTarget.getBoundingClientRect();
    return (e.clientX - box.left - KNOB / 2) / (box.width - KNOB) * last;
  };
  const down = (e) => {
    if (e.button !== 0) return;
    const i = under(e) < (at[0] + at[1]) / 2 ? 0 : 1;
    drag.current = { i, x: e.clientX, moving: e.pointerType === 'mouse' };
    e.currentTarget.setPointerCapture(e.pointerId);
    if (drag.current.moving) move(i, Math.round(under(e)));
  };
  const go = (e) => {
    const d = drag.current;
    if (!d) return;
    // A finger may be on its way to scroll the page, which cancels the pointer.
    if (!d.moving && Math.abs(e.clientX - d.x) > 4) d.moving = true;
    if (d.moving) move(d.i, Math.round(under(e)));
  };
  const up = (e) => {
    const d = drag.current;
    drag.current = null;
    if (d) move(d.i, Math.round(under(e)));
  };
  return (
    <div class="field" role="group" aria-label={label}>
      <Label changed={least.changed || most.changed}>{label}</Label>
      <span>{said ? fill(f.perHour, { size: said }) : w.sizeNoLimit}</span>
      <div class="size-range" style={{ '--from': at[0] / last, '--to': at[1] / last }} onPointerDown={down} onPointerMove={go} onPointerUp={up} onPointerCancel={() => { drag.current = null; }}
        onMouseDown={(e) => { e.preventDefault(); if (drag.current) inputs[drag.current.i].current.focus({ preventScroll: true }); }}>
        {[least, most].map(({ value }, i) => (
          <input key={i} ref={inputs[i]} type="range" min={0} max={last} step={1} value={at[i]} aria-label={names[i]}
            aria-valuetext={value > 0 ? fill(f.perHour, { size: gb2(value) }) : [f.noMinimum, f.noMaximum][i]}
            onInput={(e) => { e.currentTarget.value = move(i, Number(e.currentTarget.value)); }} />
        ))}
      </div>
      <span class="ends muted small" aria-hidden="true"><span>{f.noMinimum}</span><span>{f.noMaximum}</span></span>
      {said && <small class="muted">{fill(w.sizeFor, { size: sizes(least.value * per, most.value * per), what })}</small>}
    </div>
  );
}
const KNOB = 26; // as wide as in style.css

// What a resolution needs compared to 1080p, as goodRatio in internal/release.
const goodRatio = { '2160p': 3, '1080p': 1, '720p': 0.5, '576p': 0.25, '480p': 0.25 };

// GoodSize is one slider for every resolution. It is kept as the size of 1080p.
function GoodSize() {
  const { s } = useContext(Draft);
  const { value, onChange, changed } = useSetting('profile.goodMBPerHour');
  const mb = value || 0;
  const used = [...(s.profile.resolutions || []), ...(s.profile.tvResolutions || [])];
  const text = mb ? fill(f.goodFrom, { size: gb(mb) }) : w.off;
  return (
    <div class="wide good-size">
      <label class="field">
        <Label changed={changed}>{f.goodSize}</Label>
        <span>{text}</span>
        <input type="range" min={0} max={Math.max(10000, mb)} step={500} value={mb} aria-valuetext={text} onInput={(e) => onChange(Number(e.currentTarget.value))} />
        <span class="ends muted small" aria-hidden="true"><span>{w.off}</span><span>{f.biggerFiles}</span></span>
        {mb > 0 && <small class="muted">{f.smallerLower}</small>}
      </label>
      {mb > 0 && (
        <Fold label={f.goodPer}>
          <dl class="info-list wide">
            {RESOLUTIONS.filter((r) => used.includes(r)).map((r) => (
              <div key={r}><dt>{r}</dt><dd>{fill(f.perHour, { size: gb2(mb * goodRatio[r]) })}<span class="muted small block">{fill(w.sizeFor, { size: gb(mb * goodRatio[r] * 2), what: f.movieOf2 })}</span></dd></div>
            ))}
          </dl>
        </Fold>
      )}
    </div>
  );
}

// Fold is one line that opens to the settings inside, so a page starts short.
// path is what it holds, or a list, to mark a change inside; on is the path of
// its switch, if it has one.
function Fold({ label, hint, path = [], on, start = false, children }) {
  const { s, saved, set } = useContext(Draft);
  const [open, setOpen] = useState(useContext(Found) || start);
  const changed = [path].flat().some((p) => !same(at(s, p) ?? null, at(saved, p) ?? null));
  return (
    <div class="fold wide">
      <div class="fold-head">
        <button type="button" class="plain" aria-expanded={open} onClick={() => setOpen(!open)}>
          <span class="grow"><Label changed={changed}>{label}</Label>{hint && <small class="muted wrap">{hint}</small>}</span>
          <Icon name={open ? 'open' : 'right'} />
        </button>
        {on && <input type="checkbox" role="switch" aria-label={label} checked={!!at(s, on)} onChange={() => set(on, !at(s, on))} />}
      </div>
      {open && <div class="fields">{children}</div>}
    </div>
  );
}

function Toggle({ path, label, hint }) {
  const { value, onChange, changed, fixed } = useSetting(path);
  return (
    <label class={`switch ${fixed ? 'off' : ''}`}>
      <span><Label changed={changed}>{label}</Label>{(fixed || hint) && <small class="muted">{fixed || hint}</small>}</span>
      <input type="checkbox" role="switch" disabled={!!fixed} checked={!!value} onChange={() => onChange(!value)} />
    </label>
  );
}

function Select({ path, label, options }) {
  const { value, onChange, changed } = useSetting(path);
  return (
    <label class="field">
      <Label changed={changed}>{label}</Label>
      <select value={value || options[0][0]} onChange={(e) => onChange(e.currentTarget.value)}>
        {options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
    </label>
  );
}

// Tags edits a list of words. Enter, a comma or leaving the field adds one.
function Tags({ path, label, hint, placeholder = 'Add' }) {
  const { list, onChange, changed, kept, from } = useList(path);
  const [text, setText] = useState('');
  const add = () => {
    const more = text.split(',').map((x) => x.trim()).filter((x) => x && !list.includes(x));
    if (more.length) onChange([...list, ...more]);
    setText('');
  };
  return (
    <div class="field wide">
      <Label changed={changed}>{label}</Label>
      <div class="tags">
        {list.map((v) => <Tag key={v} name={v} kept={kept(v)} onRemove={() => onChange(list.filter((x) => x !== v))} />)}
        <input aria-label={`Add to ${label}`} placeholder={placeholder} value={text} autocomplete="off" spellcheck={false}
          onInput={(e) => setText(e.currentTarget.value)} onBlur={add}
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (e.key === 'Enter' || e.key === ',') { e.preventDefault(); add(); }
            else if (e.key === 'Backspace' && !text && list.length && !kept(list.at(-1))) onChange(list.slice(0, -1));
          }} />
      </div>
      <Hints of={[hint, from()]} />
    </div>
  );
}

// Languages picks languages by name; the settings keep their codes.
function Languages({ path, label, hint, special = {} }) {
  const { list, onChange, changed, kept, from } = useList(path);
  const name = (l) => special[l] || languageName(l);
  const rest = [...Object.keys(special), ...[...allLanguages].sort((a, b) => name(a).localeCompare(name(b)))].filter((l) => !list.includes(l));
  return (
    <div class="field wide">
      <Label changed={changed}>{label}</Label>
      <div class="tags">
        {list.map((l) => <Tag key={l} name={name(l)} kept={kept(l)} onRemove={() => onChange(list.filter((x) => x !== l))} />)}
        <select aria-label={`Add to ${label}`} value="" onChange={(e) => e.currentTarget.value && onChange([...list, e.currentTarget.value])}>
          <option value="">Add a language</option>
          {rest.map((l) => <option key={l} value={l}>{name(l)}</option>)}
        </select>
      </div>
      <Hints of={[hint, from(name)]} />
    </div>
  );
}

const RESOLUTIONS = ['2160p', '1080p', '720p', '576p', '480p'];

// Ladder orders the allowed resolutions, best first.
function Ladder({ path, label, hint }) {
  const { list, onChange, changed, kept, from } = useList(path);
  const move = (i, by) => { const l = [...list]; [l[i], l[i + by]] = [l[i + by], l[i]]; onChange(l); };
  const rest = RESOLUTIONS.filter((r) => !list.includes(r));
  return (
    <div class="field" role="group" aria-label={label}>
      <Label changed={changed}>{label}</Label>
      <ol class="ladder">
        {list.map((r, i) => (
          <li key={r}>
            <b class="grow">{r}</b>
            <button type="button" class="icon plain" disabled={i === 0} aria-label={`Move ${r} up`} onClick={() => move(i, -1)}><Icon name="up" size={16} /></button>
            <button type="button" class="icon plain" disabled={i === list.length - 1} aria-label={`Move ${r} down`} onClick={() => move(i, 1)}><Icon name="down" size={16} /></button>
            <button type="button" class="icon plain" disabled={kept(r)} aria-label={`Do not allow ${r}`} onClick={() => onChange(list.filter((x) => x !== r))}><Icon name="x" size={16} /></button>
          </li>
        ))}
      </ol>
      {rest.length > 0 && (
        <div class="tags">{rest.map((r) => <button key={r} type="button" class="add" onClick={() => onChange([...list, r])}><Icon name="plus" size={14} />{r}</button>)}</div>
      )}
      <Hints of={[hint, from()]} />
    </div>
  );
}

function Events({ path }) {
  const { value, onChange, changed } = useSetting(path);
  const v = value || [];
  return (
    <div class="field wide">
      <Label changed={changed}>Send for</Label>
      <div class="checks-inline">
        {eventKinds.map(([k, l]) => <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />)}
      </div>
      <small class="muted">Tick none to get all.</small>
    </div>
  );
}

const eventKinds = [
  ['requested', 'New requests'], ['approved', 'Request approved'], ['declined', 'Request declined'], ['withdrawn', 'Request withdrawn'], ['grabbed', 'Download started'],
  ['imported', 'Ready to watch'], ['failed', 'Download failed'], ['removed', 'Download removed'], ['subtitle', 'Subtitle added'], ['deleted', 'Removed from library'],
  ['upgraded', 'New version'], ['broken', strings.notify.brokenBoth],
  ['problem', 'Problem reported'], ['answered', strings.notify.answered],
];

// RunTest saves first, because the server tests what is saved, then lists
// each check with its result.
function RunTest({ label, run }) {
  const { dirty, save } = useContext(Draft);
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const go = async () => {
    setBusy(true);
    setRes(null);
    try { if (dirty) await save(); setRes(await run()); } catch (e) { setRes({ ok: false, message: e.message }); }
    setBusy(false);
  };
  return (
    <div class="test wide">
      <button type="button" disabled={busy} onClick={go}>{busy ? 'Working…' : dirty ? `Save and ${label[0].toLowerCase()}${label.slice(1)}` : label}</button>
      {res && (
        <ul class="steps" role="status">
          {(res.steps || [{ name: res.ok ? 'Works' : 'Failed', status: res.ok ? 'ok' : 'fail', detail: res.message }]).map((x, i) => (
            <li key={i} class={x.status}><Icon name={{ ok: 'check', warn: 'warn', fail: 'x' }[x.status] || 'info'} /><span class="wrap"><strong>{x.name}</strong> {x.detail}</span></li>
          ))}
        </ul>
      )}
    </div>
  );
}
const Test = ({ service, label = 'Test' }) => <RunTest label={label} run={() => api.post(`/settings/test/${service}`)} />;
const NotifyTest = ({ body, label }) => (
  <RunTest label={label} run={async () => { await api.post('/notify/test', body); return { ok: true, message: 'Sent. Check your inbox or channel.' }; }} />
);

const Group = ({ title, children }) => <fieldset>{title && <legend>{title}</legend>}<div class="fields">{children}</div></fieldset>;
const gb2 = (mb) => `${+(mb / 1000).toFixed(2)} GB`;
const gb = (mb) => `${+(mb / 1000).toFixed(1)} GB`;

// ---------------------------------------------------------------- sections

function Quality() {
  const { s } = useContext(Draft);
  return (
    <>
      <Group title="Resolution">
        <Ladder path="profile.resolutions" label="Movie resolutions, best first" hint="Anything not listed is rejected." />
        <Ladder path="profile.tvResolutions" label="Series resolutions, best first" hint={f.seriesResolutionsHint} />
      </Group>
      <Group title="Size">
        <SizeRange kind="movie" label={f.movies} names={[f.moviesMin, f.moviesMax]} minutes={120} what={f.movieOf2} />
        <SizeRange kind="episode" label={f.series} names={[f.seriesMin, f.seriesMax]} minutes={45} what={f.episodeOf45} />
        <GoodSize />
      </Group>
      <Group title="Language">
        <Languages path="profile.languages" label="Accepted languages" special={{ original: 'Original language', multi: f.multi }} hint={f.languagesHint} />
      </Group>
      <Group title={f.better}>
        <Toggle path="profile.upgrades" label={f.upgrades} hint={s.profile?.upgrades ? f.upgradesOn : f.upgradesOff} />
        {s.profile?.upgrades && <Select path="profile.upgradeUntil" label={f.upgradeUntil} options={[['webdl', f.upgradeWebdl], ['any', f.upgradeAny], ['bluray', f.upgradeBluray], ['remux', f.upgradeRemux]]} />}
      </Group>
      <Group title={f.more}>
        <Fold label={f.taste} hint={f.tasteHint} path={['minSeeders', 'preferX265', 'preferredWords', 'blockedWords'].map((k) => `profile.${k}`)}>
          <Field path="profile.minSeeders" label={f.minSeeders} type="number" />
          <Toggle path="profile.preferX265" label={f.preferX265} />
          <Tags path="profile.preferredWords" label={f.preferredWords} />
          <Tags path="profile.blockedWords" label={f.blockedWords} />
        </Fold>
        <Fold label={f.timing} hint={f.timingHint} path={['profile.waitForDigital', 'profile.digitalFallbackDays', 'searchIntervalMinutes', 'feedIntervalMinutes']}>
          <Toggle path="profile.waitForDigital" label={f.waitDigital} />
          <Field path="profile.digitalFallbackDays" label={f.fallbackDays} type="number" unit={f.daysAfter} />
          <Field path="searchIntervalMinutes" label={f.searchEvery} type="number" unit={f.minutes} />
          <Field path="feedIntervalMinutes" label={f.feedEvery} type="number" unit={f.minutes} hint={f.feedEveryHint} />
        </Fold>
      </Group>
    </>
  );
}

function Indexers() {
  const { s, set } = useContext(Draft);
  const torznab = s.indexers.torznab || [];
  const site = (key, name, hint, more) => (
    <Fold key={key} label={name} hint={hint} path={`indexers.${key}`} on={`indexers.${key}.enabled`}>
      <Field path={`indexers.${key}.baseUrl`} label={f.baseUrl} />
      {more}
    </Fold>
  );
  return (
    <>
      <Group title={f.sites}>
        {site('yts', 'YTS', f.movies)}
        {site('eztv', 'EZTV', f.series)}
        {site('tpb', 'The Pirate Bay', strings.types.both)}
        {site('limetorrents', 'LimeTorrents', strings.types.both)}
        {site('1337x', '1337x', f.needsSolver)}
        {site('rutracker', 'RuTracker', f.needsSolverAccount, <>
          <Field path="indexers.rutracker.username" label={f.username} />
          <Field path="indexers.rutracker.password" label={f.password} type="password" />
        </>)}
        <Fold label={f.solver} hint={s.indexers.flareSolverrUrl || f.notSet} path="indexers.flareSolverrUrl">
          <Field path="indexers.flareSolverrUrl" label={f.url} placeholder="http://flaresolverr:8191" hint={f.solverHint} />
        </Fold>
      </Group>
      <Group title={f.feeds}>
        <p class="muted wide">{f.torznab}</p>
        {torznab.map((t, i) => (
          <Fold key={i} label={t.name || f.newFeed} hint={t.url} path={`indexers.torznab.${i}`} on={`indexers.torznab.${i}.enabled`} start={!t.url}>
            <Field path={`indexers.torznab.${i}.name`} label={f.name} />
            <Field path={`indexers.torznab.${i}.url`} label={f.torznabUrl} />
            <Field path={`indexers.torznab.${i}.apiKey`} label={f.apiKey} type="password" />
            <div class="wide"><button type="button" class="danger" onClick={() => set('indexers.torznab', torznab.filter((_, j) => j !== i))}><Icon name="trash" size={16} />{f.removeFeed}</button></div>
          </Fold>
        ))}
        <div class="wide"><button type="button" onClick={() => set('indexers.torznab', [...torznab, { name: '', url: '', apiKey: '', enabled: true }])}><Icon name="plus" size={16} />{f.addFeed}</button></div>
      </Group>
      <Group title={f.tryIt}>
        <Test service="indexers" label={f.testIndexers} />
        <div class="wide"><a href="#/system">{f.health}</a></div>
      </Group>
    </>
  );
}

function QBittorrent() {
  const { data: folders } = useFetch('/qbittorrent/paths');
  return (
    <>
      <Group title="Connection">
        <Field path="qbittorrent.url" label="URL" placeholder="http://qbittorrent:8888" />
        <Field path="qbittorrent.username" label="Username" />
        <Field path="qbittorrent.password" label="Password" type="password" />
        <Test service="qbittorrent" />
      </Group>
      <Group title={f.more}>
        <Fold label={f.categories} hint={f.categoriesHint} path={['qbittorrent.movieCategory', 'qbittorrent.tvCategory', 'paths.moviesSavePath', 'paths.tvSavePath']}>
          <Field path="qbittorrent.movieCategory" label={f.movieCategory} />
          <Field path="qbittorrent.tvCategory" label={f.seriesCategory} />
          <Field path="paths.moviesSavePath" label={f.moviesFolder} placeholder={folders?.movies || ''} />
          <Field path="paths.tvSavePath" label={f.seriesFolder} placeholder={folders?.tv || ''} />
        </Fold>
      </Group>
    </>
  );
}

function Import() {
  return (
    <>
      <Group title={f.libraryFolders}>
        <Field path="paths.moviesLibrary" label={f.moviesLibrary} placeholder="/data/Movies" />
        <Field path="paths.tvLibrary" label={f.seriesLibrary} placeholder="/data/Series" />
        <Test service="library" label={f.testFolders} />
      </Group>
      <Group title={f.afterDownload}>
        <Toggle path="import.renameFiles" label={f.rename} />
        <Toggle path="import.removeAfterImport" label={f.removeAfter} />
      </Group>
      <Group title={f.more}>
        <Fold label={f.limits} hint={f.safetyHint} path={['import.strikeLimit', 'import.minFreeGB', 'import.blockedExtensions']}>
          <Field path="import.strikeLimit" label={f.strikes} type="number" unit={f.checks} hint={f.strikesHint} />
          <Field path="import.minFreeGB" label={f.keepFree} type="number" unit="GB" hint={f.keepFreeHint} />
          <Tags path="import.blockedExtensions" label={f.blockedExtensions} placeholder=".exe" />
        </Fold>
        <Fold label={f.differentPaths} hint={f.onlyIfDiffer} path={['paths.downloadMap', 'paths.jellyfinMap']}>
          <Field path="paths.downloadMap.from" label={f.downloadsQbit} />
          <Field path="paths.downloadMap.to" label={f.sameSeer} />
          <Field path="paths.jellyfinMap.from" label={f.librarySeer} placeholder="/data" />
          <Field path="paths.jellyfinMap.to" label={f.sameJellyfin} placeholder="/media" />
        </Fold>
      </Group>
    </>
  );
}

function General() {
  return (
    <>
      <Group title="Address">
        <Field path="notify.seerUrl" label="Public URL" placeholder="https://seer.example.com" hint="For the links in emails and webhooks." />
      </Group>
      {can('admin') && <Group title="Backup"><Backup /></Group>}
    </>
  );
}

function Jellyfin() {
  const { s } = useContext(Draft);
  const sync = () => api.post('/jellyfin/sync').then(() => toast('Jellyfin import started.'), (e) => toast(e.message, true));
  return (
    <>
      <Group title={f.connection}>
        <Field path="jellyfin.url" label={f.url} placeholder="http://jellyfin:8096" />
        <Field path="jellyfin.apiKey" label={f.apiKey} type="password" hint={f.apiKeyJellyfin} />
        <Test service="jellyfin" />
      </Group>
      <Group title={f.more}>
        <Fold label={f.otherAddress} hint={s.jellyfin.publicUrl || f.otherAddressHint} path="jellyfin.publicUrl">
          <Field path="jellyfin.publicUrl" label={f.publicLinks} placeholder={s.jellyfin.url || 'https://jellyfin.example.com'} />
        </Fold>
        <div class="wide"><button type="button" onClick={sync}><Icon name="refresh" size={16} />{f.importNow}</button></div>
      </Group>
    </>
  );
}

function Playing() {
  const { s, dirty } = useContext(Draft);
  const { data } = useFetch(can('cast') ? '/cast' : null, 5000);
  return (
    <>
      <Group>
        <Toggle path="play.enabled" label={f.playOn} hint={f.playHint} />
      </Group>
      <Group title={f.tvs}>
        <Toggle path="play.cast" label={f.castOn} hint={f.castHint} />
        {s.play.enabled && s.play.cast && data && (
          <div class="wide">
            <strong>{data.devices.length ? f.found : f.noTV}</strong>
            {data.devices.map((d) => <p key={d.id} class="inline found-tv"><Icon name="cast" />{d.name}<span class="muted small">{tvLine(d)}</span></p>)}
            <p class="muted small">{dirty ? f.saveToLook : f.looks}</p>
          </div>
        )}
        {s.play.cast && <>
          <Fold label={f.tvMissing} hint={f.tvMissingHint} path="play.chromecasts">
            <Tags path="play.chromecasts" label={f.tvAddresses} placeholder="192.168.1.20" hint={f.tvAddressesHint} />
          </Fold>
          <Fold label={f.castApp} hint={f.castAppShort} path="play.castApp">
            <Field path="play.castApp" label={f.castApp} placeholder={data?.app || '1A2B3C4D'} hint={fill(f.castAppHint, { address: `${(s.notify.seerUrl || location.origin).replace(/\/+$/, '')}/play/tv/` })} />
          </Fold>
        </>}
      </Group>
      <Group title={f.streams}>
        <Toggle path="play.stream.enabled" label={f.streamsOn} hint={f.streamsHint} />
        {s.play.stream?.enabled && (
          <Fold label={f.streamsMore} hint={f.streamsMoreHint} path={['play.stream.bufferMB', 'play.stream.streams', 'play.stream.qbittorrentLimits', 'play.stream.port']}>
            <Field path="play.stream.bufferMB" label={f.streamsBuffer} type="number" unit="MB" hint={f.streamsBufferHint} />
            <Field path="play.stream.streams" label={f.streamsMost} type="number" />
            <Toggle path="play.stream.qbittorrentLimits" label={f.streamsLimits} hint={f.streamsLimitsHint} />
            <Field path="play.stream.port" label={f.streamsPort} type="number" hint={f.streamsPortHint} />
          </Fold>
        )}
      </Group>
    </>
  );
}

function Subtitles() {
  const { s } = useContext(Draft);
  return (
    <>
      <Group title="What you want">
        <Toggle path="subtitles.enabled" label="Find subtitles after import" />
        <Toggle path="subtitles.preferNonHI" label="No hearing-impaired (HI) tags" />
        <Toggle path="subtitles.upgrade" label="Replace subtitles when a better match appears" />
        <Languages path="subtitles.languages" label="Languages" />
      </Group>
      <Group title={f.subtitleSites}>
        <Toggle path="subtitles.subVault" label="SubVault" hint={f.series} />
        <Toggle path="subtitles.yify" label="YIFY Subtitles" hint={f.movies} />
        <Fold label={f.openSubtitles} hint={s.subtitles.openSubtitlesApiKey ? strings.types.both : f.notSet} path={['ApiKey', 'Username', 'Password'].map((k) => `subtitles.openSubtitles${k}`)}>
          <Field path="subtitles.openSubtitlesApiKey" label={f.apiKey} type="password" hint={f.openSubtitlesHint} />
          <Field path="subtitles.openSubtitlesUsername" label={f.usernameOptional} hint={f.usernameOptionalHint} />
          <Field path="subtitles.openSubtitlesPassword" label={f.passwordOptional} type="password" />
        </Fold>
        <Test service="subtitles" label={f.testSubtitles} />
      </Group>
    </>
  );
}

function TMDB() {
  return (
    <Group title="Connection">
      <Field path="tmdb.apiKey" label="API key or read access token" type="password" hint="Free at themoviedb.org → Settings → API" />
      <Field path="tmdb.language" label="Language" placeholder="en-US" />
      <Field path="tmdb.region" label="Region" placeholder="NL" hint="For streaming providers and release dates" />
      <Test service="tmdb" />
    </Group>
  );
}

function UsersSection() {
  const { value, onChange, changed } = useSetting('users.defaultPermissions');
  const v = value || [];
  return (
    <>
      <Group title="New users">
        <div class="field wide">
          <Label changed={changed}>New users can</Label>
          <div class="checks-inline">
            {[['watch', 'Watch'], ['cast', strings.users.castName], ['stream', strings.users.stream], ['request', 'Request'], ['auto_approve', 'Auto-approve'], ['manage_requests', 'Manage requests'], ['manage_library', 'Manage library'], ['manage_downloads', 'Manage downloads'], ['manage_settings', 'Manage settings'], ['manage_users', 'Manage users']].map(([k, l]) => (
              <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />
            ))}
          </div>
          {v.some((x) => ['manage_settings', 'manage_users'].includes(x)) && <small class="warn"><Icon name="warn" size={16} />Every new user can then change {v.includes('manage_users') ? 'permissions' : 'these settings'}.</small>}
        </div>
        <Tags path="users.allowed" label="Only these Jellyfin users may sign in" placeholder="Username" hint={f.allowedHint} />
      </Group>
      <Group title="Limits">
        <Field path="users.weeklyLimit" label="Requests per user per week" type="number" hint="0 = no limit" />
      </Group>
    </>
  );
}

function Email() {
  const { s } = useContext(Draft);
  const [testTo, setTestTo] = useState('');
  return (
    <>
      <Toggle path="notify.email.enabled" label="Enable email notifications" />
      {s.notify?.email?.enabled && <>
        <Group title="Mail server">
          <Field path="notify.email.host" label="Host" placeholder="smtp.example.com" />
          <Field path="notify.email.port" label="Port" type="number" hint="25, 465 or 587" />
          <Field path="notify.email.username" label="Username" />
          <Field path="notify.email.password" label="Password" type="password" />
          <Toggle path="notify.email.smtps" label="SMTPS" hint="On for port 465, off for 587" />
          <Toggle path="notify.email.insecureSkipVerify" label="Ignore certificate errors" hint="Not recommended" />
          <Field path="notify.email.from" label="From address" placeholder="seer <noreply@example.com>" />
        </Group>
        {can('manage_users') && <p>Choose who gets which emails under <a href="#/users">Users</a>.</p>}
        <Group title="Try it">
          <label class="field"><Label>Send the test email to</Label><input type="email" value={testTo} placeholder="you@example.com" onInput={(e) => setTestTo(e.currentTarget.value)} /></label>
          <NotifyTest label="Send test email" body={{ kind: 'email', to: testTo }} />
        </Group>
      </>}
    </>
  );
}

const formats = [['json', 'JSON'], ['discord', 'Discord'], ['ntfy', 'ntfy'], ['gotify', 'Gotify']];

function Webhooks() {
  const { s, set } = useContext(Draft);
  const hooks = s.notify?.webhooks || [];
  const urls = { discord: 'https://discord.com/api/webhooks/…', ntfy: 'https://ntfy.sh/your-topic', gotify: 'https://gotify.example.com/message' };
  return (
    <div class="fields">
      {hooks.map((h, i) => (
        <Fold key={i} label={h.name || f.newWebhook} hint={formats.find(([k]) => k === h.format)?.[1]} path={`notify.webhooks.${i}`} start={!h.url}>
          <Field path={`notify.webhooks.${i}.name`} label="Name" />
          <Select path={`notify.webhooks.${i}.format`} label="Format" options={formats} />
          <Field path={`notify.webhooks.${i}.url`} label="URL" placeholder={urls[h.format] || 'https://…'} />
          {(h.format === 'ntfy' || h.format === 'gotify') && (
            <Field path={`notify.webhooks.${i}.token`} label={h.format === 'gotify' ? 'App token' : 'Access token (optional)'} type="password" />
          )}
          <Events path={`notify.webhooks.${i}.events`} />
          <NotifyTest label="Send test" body={{ kind: 'webhook', index: i }} />
          <div class="wide"><button type="button" class="danger" onClick={() => set('notify.webhooks', hooks.filter((_, j) => j !== i))}><Icon name="trash" size={16} />Remove webhook</button></div>
        </Fold>
      ))}
      <div class="wide"><button type="button" onClick={() => set('notify.webhooks', [...hooks, { name: '', url: '', format: 'discord', events: [] }])}><Icon name="plus" size={16} />Add webhook</button></div>
    </div>
  );
}

// The import uses the saved quality settings, not the draft.
function Arr() {
  const { saved } = useContext(Draft);
  const { resolutions, tvResolutions } = saved.profile;
  return <ArrImport defaults={{ movie: resolutions, tv: tvResolutions?.length ? tvResolutions : resolutions }} />;
}

function Claude() {
  const { s, saved } = useContext(Draft);
  return (
    <>
      <Group>
        <div class="wide"><Toggle path="mcp.enabled" label="Let Claude use seer" hint="Claude can look at your library, history and logs, search, add titles and start downloads. Only administrators can connect it, and it never sees passwords or API keys." /></div>
        {saved.mcp?.enabled && <Address url={`${(s.notify?.seerUrl || location.origin).replace(/\/+$/, '')}/mcp`} />}
      </Group>
      {can('admin') && <Group title="Connected apps"><Connections /></Group>}
    </>
  );
}

const bodies = { general: General, quality: Quality, indexers: Indexers, qbittorrent: QBittorrent, import: Import, jellyfin: Jellyfin, play: Playing, arr: Arr, subtitles: Subtitles, tmdb: TMDB, users: UsersSection, email: Email, webhooks: Webhooks, claude: Claude };

// ---------------------------------------------------------------- what needs a look

const listed = new Intl.ListFormat('en-GB');
const count = (n, one) => `${n || 'no'} ${one}${n === 1 ? '' : 's'}`;

const failingOf = (system) => (system?.indexers || []).filter((x) => x.status === 'failing');

// missing says what a section can't do without, or nothing.
const missing = {
  indexers: (s, system) => system && !system.indexers.length && 'No indexer is on, so seer finds nothing.',
  qbittorrent: (s) => !s.qbittorrent.url && 'seer can\'t download anything until it knows where qBittorrent is.',
  import: (s) => {
    const none = [!s.paths.moviesLibrary && 'movies', !s.paths.tvLibrary && 'series'].filter(Boolean);
    return none.length > 0 && `There is no folder for ${listed.format(none)} yet.`;
  },
  jellyfin: (s) => !s.jellyfin.url && 'Without Jellyfin only the fallback admin can sign in.',
  tmdb: (s) => !s.tmdb.apiKey && 'seer can\'t find any title without an API key of TMDB.',
  email: (s) => s.notify?.email?.enabled && !s.notify.email.host && 'Emails are on, but there is no mail server yet.',
};

// Warnings stands above a section while something in it needs a look.
function Warnings({ section, system }) {
  const { s } = useContext(Draft);
  const text = missing[section]?.(s, system);
  const failing = section === 'indexers' ? failingOf(system) : [];
  if (!text && !failing.length) return null;
  return (
    <div class="warnings">
      {text && <div class="trouble"><Icon name="warn" /><div class="grow">{text}</div></div>}
      {failing.map((x) => (
        <div class="trouble" key={x.name}>
          <Icon name="warn" /><div class="grow"><strong>{x.name}</strong> {x.trouble}
            <details class="small"><summary>Details</summary><code>{x.lastError}</code></details></div>
        </div>
      ))}
    </div>
  );
}

// ---------------------------------------------------------------- overview

// stateOf says how a section is doing: [state, text]. Only what seer tested is
// ok or bad; what is on but untested is 'on', the rest 'off'.
function stateOf(key, s, system) {
  const c = system?.checks?.find((x) => x.name === { qbittorrent: 'qBittorrent', jellyfin: 'Jellyfin', tmdb: 'TMDB', subtitles: 'Subtitles' }[key]);
  const checked = c ? [c.ok ? 'ok' : 'bad', c.problem || c.detail] : ['off', 'Checking…'];
  const failing = failingOf(system);
  const disk = system?.disks?.find((d) => d.error);
  const full = system?.disks?.find((d) => d.low);
  const hooks = (s.notify?.webhooks || []).length;
  switch (key) {
    case 'general': return s.notify?.seerUrl ? ['on', s.notify.seerUrl] : ['off', 'Not set, so emails have no links'];
    case 'quality': return ['on', `Movies in ${s.profile.resolutions?.[0] || 'nothing'}, series in ${s.profile.tvResolutions?.[0] || 'the same'}`];
    case 'indexers': return !system ? ['off', 'Checking…'] : failing.length ? ['bad', failing.map((x) => `${x.name}: ${x.trouble}`).join(' ')]
      : system.indexers.length ? [system.indexers.every((x) => x.status === 'ok') ? 'ok' : 'on', `${system.indexers.length} in use`] : ['bad', 'None, so seer finds nothing'];
    case 'import': return !system ? ['off', 'Checking…'] : disk ? ['bad', `${disk.path}: ${disk.error}`] : full ? ['bad', `${full.path} is nearly full, so downloads wait`]
      : system.disks?.length ? ['ok', `${s.paths.moviesLibrary || 'No movies folder'}, ${s.paths.tvLibrary || 'no series folder'}`] : ['bad', 'No folders yet'];
    case 'subtitles': return s.subtitles.enabled ? checked : ['off', 'Off'];
    case 'play': return s.play?.enabled ? ['on', s.play.cast ? w.playBoth : w.playOwn] : ['off', 'Off'];
    case 'users': return ['on', s.users?.weeklyLimit ? `${count(s.users.weeklyLimit, 'request')} a week` : 'No weekly limit'];
    case 'email': return s.notify?.email?.enabled ? ['on', `On, through ${s.notify.email.host || 'no server yet'}`] : ['off', 'Off'];
    case 'webhooks': return hooks ? ['on', `${hooks} set up`] : ['off', 'None'];
    case 'claude': return s.mcp?.enabled ? ['on', 'On'] : ['off', 'Off'];
    case 'arr': return ['off', 'Move your library over'];
    default: return checked;
  }
}

const stateNames = { ok: 'Works', bad: 'Problem', on: 'Set up, not tested', off: 'Off' };

function Overview({ system }) {
  const { s } = useContext(Draft);
  return (
    <div class="connections">
      {Object.entries(GROUPS).map(([group, name]) => (
        <section key={group} aria-label={name}>
          <h3>{name}</h3>
          {SECTIONS.filter((x) => x.group === group).map(({ key, label }) => {
            const [state, text] = stateOf(key, s, system);
            return (
              <a key={key} class={`connection ${state === 'bad' ? 'bad' : ''}`} href={`#/settings/${key}`}>
                {state === 'ok' || state === 'bad' ? <Icon name={state === 'ok' ? 'check' : 'warn'} size={22} /> : <i class={`light ${state}`} />}
                <span class="grow"><strong>{label}<span class="sr">, {stateNames[state]}</span></strong><span class="small wrap">{text}</span></span><Icon name="right" />
              </a>
            );
          })}
        </section>
      ))}
    </div>
  );
}

// ---------------------------------------------------------------- page

function Sections({ section, system }) {
  const [find, setFind] = useState('');
  const [found, setFound] = useState(false); // opens what is folded, as what you looked for may be in there
  const { s } = useContext(Draft);
  const q = find.trim().toLowerCase();
  const cur = section && (SECTIONS.find((x) => x.key === section) || SECTIONS[0]);
  const Body = cur && bodies[cur.key];
  const hits = SECTIONS.map((x) => ({ ...x, found: q ? x.terms.filter((t) => t.toLowerCase().includes(q)) : [], named: x.label.toLowerCase().includes(q) }))
    .filter((x) => !q || x.named || x.found.length);
  const link = (key, label, found, problem) => (
    <a key={key} href={`#/settings${key && `/${key}`}`} class={key === (cur?.key || '') ? 'on' : ''} aria-current={key === (cur?.key || '') ? 'true' : undefined} onClick={() => setFound(!!q)}>
      <span class="grow"><strong>{label}</strong>{found && <span class="small">{found}</span>}</span>
      {problem && <Icon name="warn" />}
    </a>
  );
  return (
    <>
      <div class="page-head"><h1>Settings</h1></div>
      <div class="every">
        <div class="every-nav">
          <input class="search" type="search" aria-label="Find a setting" placeholder="Find a setting" value={find} onInput={(e) => setFind(e.currentTarget.value)}
            onKeyDown={(e) => { if (e.key === 'Enter' && hits.length) { setFind(''); setFound(true); location.hash = `#/settings/${hits[0].key}`; } }} />
          <select class="every-select" aria-label="Section" value={cur?.key || ''} onChange={(e) => { setFound(false); location.hash = `#/settings${e.currentTarget.value && `/${e.currentTarget.value}`}`; }}>
            <option value="">Overview</option>
            {SECTIONS.map((x) => <option key={x.key} value={x.key}>{x.label}</option>)}
          </select>
          <nav aria-label="Sections" class={q ? 'finding' : ''}>
            {!q && link('', 'Overview')}
            {hits.map((x, i) => [
              !q && x.group !== hits[i - 1]?.group && <h3 key={x.group}>{GROUPS[x.group]}</h3>,
              link(x.key, x.label, x.found.slice(0, 3).join(', '), stateOf(x.key, s, system)[0] === 'bad'),
            ])}
            {!hits.length && <p class="muted">No setting is called that.</p>}
          </nav>
        </div>
        <div class="every-body" key={`${cur?.key || ''}${found}`}>
          <h2>{cur ? cur.label : 'Overview'}</h2>
          {cur ? <><Warnings section={cur.key} system={system} /><Found.Provider value={found}><Body /></Found.Provider></> : <Overview system={system} />}
        </div>
      </div>
    </>
  );
}

export function Settings({ section }) {
  const [s, setS] = useState(null);
  const [saved, setSaved] = useState(null);
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const { data: system, reload } = useFetch('/system', 30000);
  const load = (x) => { setS(x); setSaved(x); };
  useEffect(() => { api.get('/settings').then(load, setErr); }, []);
  const dirty = !!s && !same(s, saved);
  // Saving sends every setting, so don't start from what they were before you
  // left this tab. Never touches what you are changing.
  const editing = useRef();
  editing.current = dirty || busy;
  useRefresh((returned) => {
    if (returned && s && !editing.current) api.get('/settings').then((x) => { if (!editing.current) load(x); }, () => {});
  });

  const set = (path, v) => {
    const next = structuredClone(s);
    const keys = path.split('.');
    let o = next;
    keys.slice(0, -1).forEach((k) => (o = o[k] ??= {}));
    o[keys.at(-1)] = v;
    setS(next);
  };
  const save = async () => { load(await api.put('/settings', s)); reload(); };
  const submit = async () => {
    setErr(null); setBusy(true);
    try { await save(); toast('Settings saved.'); } catch (e) { setErr(e); }
    setBusy(false);
  };
  useCommands([dirty && { label: 'Save settings', icon: 'check', run: submit }, dirty && { label: 'Undo changes to settings', icon: 'x', run: () => setS(saved) }]);

  useLanding(!!s);
  if (!s) return err ? <Error error={err} /> : <Skeleton kind="rows" />;
  return (
    <Draft.Provider value={{ s, saved, set, save, dirty }}>
      <section class="settings">
        <Sections section={section} system={system} />
        <Error error={err} />
        {dirty && <SaveBar busy={busy} onUndo={() => { setS(saved); setErr(null); }} onSave={submit} />}
      </section>
    </Draft.Provider>
  );
}
