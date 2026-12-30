import { img } from './api.js';
import { useEffect, useState } from 'preact/hooks';
import { Modal } from './dialog.jsx';
import { useRow } from './hooks.js';
import { Icon } from './icons.jsx';
import { fill, strings } from './strings.js';

const labels = {
  available: 'Ready', partial: strings.status.partial, downloading: 'Downloading',
  wanted: 'Searching', notfound: strings.status.notfound, space: 'No disk space', waiting: 'Waiting for release', unmonitored: 'Not downloaded', pending: 'Waiting for approval', declined: 'Declined',
};

export const statusLabel = (status) => labels[status] || status;
export function Badge({ status }) {
  if (!status) return null;
  return <span class={`tag ${status}`}>{statusLabel(status)}</span>;
}

// isLeftAlone tells that seer has something of a title but looks for nothing
// more. Of a title it has nothing of, the badge says so already.
export const isLeftAlone = (m) => !m.monitored && !['unmonitored', 'pending', 'declined'].includes(m.status);

export function Poster({ path, title, size, decorative }) {
  const src = img(path, size);
  return src ? <img class="poster" src={src} alt={decorative ? '' : title} loading="lazy" /> : <div class="poster empty"><span>{title}</span></div>;
}

export function Thumb({ path }) {
  return path ? <img class="thumb" src={img(path, 'w92')} alt="" loading="lazy" /> : <span class="thumb" />;
}

export function Rating({ value }) {
  if (!value) return null;
  return <span class="rating" title="TMDB score">★ {value.toFixed(1)}</span>;
}

export const typeName = (t) => (t === 'tv' ? 'Series' : 'Movie');

export function Card({ href, poster, title, year, type, status, rating, hideType, line }) {
  return (
    <a class="card" href={href}>
      <Poster path={poster} title={title} decorative />
      <span class="card-title" title={title}>{title}</span>
      <span class="card-meta muted small">
        <span>{[year, !hideType && typeName(type)].filter(Boolean).join(' · ')}</span><Rating value={rating} />
      </span>
      {line && <span class="card-line muted small" title={line}>{line}</span>}
      <Badge status={status} />
    </a>
  );
}

// line is what more there is to say, such as who somebody plays in it.
export function HitCard({ r, showType, line }) {
  return <Card href={`#/tmdb/${r.type}/${r.tmdbId}`} poster={r.posterPath} title={r.title} year={r.year} type={r.type}
    status={r.status} rating={r.voteAverage} hideType={!showType} line={line} />;
}

// Scroller is a row of cards that scrolls sideways. Its name is its own on the
// page: with it, Back returns to where the row was.
export function Scroller({ name, class: more, children }) {
  return <div class={`scroller ${more || ''}`} ref={useRow(name)}>{children}</div>;
}

// recommendedTitle heads what search shows before anything is typed.
export const recommendedTitle = (d) => (d.personal ? 'Recommended for you' : 'Popular this week');

// ExtLinks are the pages of a title or a person on other sites.
export function ExtLinks({ links }) {
  if (!links) return null;
  return (
    <dl class="dates ext-links">
      <div>
        <dt>{strings.title.moreOn}</dt>
        <dd>
          {[['TMDB', links.tmdb], ['IMDb', links.imdb]].map(([name, url]) => url && <a key={name} href={url} target="_blank" rel="noreferrer">{name}<Icon name="link" size={14} /></a>)}
        </dd>
      </div>
    </dl>
  );
}

export function Error({ error }) {
  if (!error) return null;
  return <div class="error" role="alert">{error.message || String(error)}</div>;
}

export function Spinner() {
  return <div class="spinner" role="status" aria-label="Loading" />;
}

// BackButton leads to the page before this one. Over a banner it stands on the picture.
export function BackButton({ label, ...link }) {
  return <a class="button icon back" aria-label={label} title={label} {...link}><Icon name="left" size={20} /></a>;
}

// Skeleton takes the place of a page or list while it loads for the first
// time. kind: grid, rows, ranked or title (a title page).
export function Skeleton({ kind, n = 8 }) {
  if (kind === 'title') {
    return (
      <div role="status" aria-label="Loading">
        <div class="banner"><div class="backdrop skel" /></div>
        <div class="hero over"><div class="poster skel" /><div class="hero-main"><h1 class="skel">&nbsp;</h1><p class="skel" /><p class="skel" /><p class="skel" /></div></div>
      </div>
    );
  }
  return <div class={`skels ${kind}`} role="status" aria-label="Loading">{Array.from({ length: n }, (_, i) => <i key={i} class="skel" />)}</div>;
}

export function Progress({ value }) {
  return <div class="progress"><div style={{ width: `${Math.round(value * 100)}%` }} /></div>;
}

// Seg is a switch between a few views of the same page. What narrows a list is
// a Filters. icons shows only the icons, with the labels as their names.
// options: [value, label, icon?, n?][]
export function Seg({ value, options, onChange, label, icons }) {
  return (
    <div class={`seg ${icons ? 'icons' : ''}`} role="group" aria-label={label}>
      {options.map(([v, l, i, n]) => (
        <button key={v} aria-pressed={value === v} aria-label={icons ? l : undefined} title={icons ? l : undefined} onClick={() => onChange(v)}>
          {i && <Icon name={i} size={icons ? 20 : 16} />}{!icons && l}{n != null && <b>{n}</b>}
        </button>
      ))}
    </div>
  );
}

// Filters narrows a list and says how much is in each choice. Up to five
// choices are buttons: in the column on the right, or in a row above the list
// where there is no room. More than that is a menu. bare leaves out the heading.
// options: [value, label, n?][]
export function Filters({ value, options, onChange, label, bare }) {
  const row = useRow(label); // on a phone
  return (
    <div class={`filters ${bare ? 'bare' : ''}`}>
      <h3 aria-hidden="true">{label}</h3>
      {options.length > 5 ? (
        <select aria-label={label} value={value} onChange={(e) => onChange(e.currentTarget.value)}>
          {options.map(([v, l, n]) => <option key={v} value={v}>{l}{n != null ? ` (${n})` : ''}</option>)}
        </select>
      ) : (
        <div role="group" aria-label={label} ref={row}>
          {options.map(([v, l, n]) => (
            <button key={v} aria-pressed={value === v} onClick={() => onChange(v)}><span>{l}</span>{n != null && <b>{n}</b>}</button>
          ))}
        </div>
      )}
    </div>
  );
}

// SearchField narrows a list by what you type. It stands under the page title.
export function SearchField({ label, placeholder, value, onChange }) {
  return <input class="search" type="search" aria-label={label} placeholder={placeholder} value={value} onInput={(e) => onChange(e.currentTarget.value)} />;
}

// Switch turns something on or off. Check picks things from a list.
export function Switch({ label, hint, checked, onChange, disabled }) {
  return (
    <label class="switch">
      <span>{label}{hint && <small class="muted">{hint}</small>}</span>
      <input type="checkbox" role="switch" checked={!!checked} disabled={disabled} onChange={() => onChange(!checked)} />
    </label>
  );
}

// SaveBar shows up at the bottom while there is something to save.
export function SaveBar({ busy, onUndo, onSave }) {
  // Closing the tab with unsaved changes asks first.
  useEffect(() => {
    const on = (e) => e.preventDefault();
    addEventListener('beforeunload', on);
    return () => removeEventListener('beforeunload', on);
  }, []);
  return (
    <div class="savebar" role="region" aria-label="Unsaved changes">
      <button type="button" disabled={busy} onClick={onUndo}>Undo</button>
      <button type="button" class="primary" disabled={busy} onClick={onSave}>{busy ? 'Saving…' : 'Save'}</button>
    </div>
  );
}

export function Check({ label, checked, onChange, disabled }) {
  return (
    <label class="check"><input type="checkbox" checked={!!checked} disabled={disabled} onChange={() => onChange(!checked)} /><span>{label}</span></label>
  );
}

const qualities = [['2160p'], ['2160p', '1080p'], ['1080p'], ['1080p', '720p'], ['720p'], ['720p', '480p']];

export const qualityName = (list) => list.join(', then ');
// asInSettings names the choice to follow Settings, with what that is now.
export const asInSettings = (list) => (list?.length ? fill(strings.quality.asInSettingsNow, { quality: qualityName(list) }) : strings.quality.asInSettings);

// qualitiesWith lists the choices, with cur among them when it is one of its own.
const qualitiesWith = (cur) => (!cur.length || qualities.some((l) => qualityName(l) === qualityName(cur)) ? qualities : [cur, ...qualities]);

// OptionsDialog asks for one of options: [value, label, hint]. A tap saves it,
// unless confirm is set.
function OptionsDialog({ title, about, value, options, confirm, onSave, onClose }) {
  const [chosen, setChosen] = useState(value);
  const [busy, setBusy] = useState(false);
  const save = async (v) => { setBusy(true); await onSave(v); setBusy(false); };
  return (
    <Modal title={title} about={about} class="ask" busy={busy} onClose={onClose}>
      <div class="choices" role="group" aria-label={title}>
        {options.map(([v, label, hint]) => {
          const on = String(chosen) === String(v);
          return (
            <button key={label} type="button" aria-pressed={on} disabled={busy} onClick={() => { setChosen(v); if (!confirm) save(v); }}>
              <span class="grow"><strong>{label}</strong>{hint && <span class="muted small">{hint}</span>}</span>{on && <Icon name="check" size={20} />}
            </button>
          );
        })}
      </div>
      {confirm && (
        <div class="actions">
          <button class="plain" disabled={busy} onClick={onClose}>{strings.common.cancel}</button>
          <button class="primary" disabled={busy} onClick={() => save(chosen)}>{strings.common.save}</button>
        </div>
      )}
    </Modal>
  );
}

// QualityDialog asks which resolutions to get. inSettings says what the choice
// to follow Settings comes down to now.
export const QualityDialog = ({ value, inSettings, ...props }) => (
  <OptionsDialog title={strings.quality.title} value={value || []} {...props}
    options={[[[], strings.quality.asInSettings, inSettings], ...qualitiesWith(value || []).map((l) => [l, l.length === 1 ? fill(strings.quality.only, { quality: l[0] }) : qualityName(l)])]} />
);

// betterChoices are whether better versions replace the files of a title: its
// name, a hint, and how the filter of the library says it.
const b = strings.better;
export const betterChoices = {
  '': [strings.quality.asInSettings, b.inSettingsHint, b.wordsInSettings],
  on: [b.on, b.onHint, b.wordsOn],
  off: [b.off, b.offHint, b.wordsOff],
};
export const BetterDialog = ({ value, ...props }) => (
  <OptionsDialog title={b.title} value={value || ''} {...props} options={Object.entries(betterChoices).map(([k, [label, hint]]) => [k, label, hint])} />
);

// QualitySelect picks the resolutions of one title or profile, best first. An
// empty list follows the quality settings, shown when defaults is given.
export function QualitySelect({ value, onChange, defaults, disabled }) {
  const cur = value || [];
  const key = qualityName;
  const list = qualitiesWith(cur);
  return (
    <select value={key(cur)} disabled={disabled} onChange={(e) => onChange(list.find((l) => key(l) === e.currentTarget.value) || [])}>
      <option value="">{asInSettings(defaults)}</option>
      {list.map((l) => <option key={key(l)} value={key(l)}>{l.length === 1 ? `Only ${l[0]}` : key(l)}</option>)}
    </select>
  );
}

// Drawer is a heading that opens and closes the part under it.
// Facts lists names with their values: [name, value, long]. Without a value it
// leaves the name out.
export const Facts = ({ rows }) => (
  <dl class="facts-list">
    {rows.filter((x) => x && x[1] !== undefined && x[1] !== '').map(([k, v, long]) => <div key={k} class={long ? 'long' : ''}><dt>{k}</dt><dd>{String(v)}</dd></div>)}
  </dl>
);

export function Drawer({ title, open, onToggle, children, small }) {
  return (
    <div class={`drawer ${small ? 'small-drawer' : ''}`}>
      <button class="drawer-head" aria-expanded={open} onClick={onToggle}><Icon name={open ? 'open' : 'right'} size={small ? 14 : 18} />{title}</button>
      {open && children}
    </div>
  );
}

// SectionToggle opens a row of a title's page: a season, a folder or a day.
// line says what is in it, and children go after that.
export function SectionToggle({ open, title, line, onToggle, children }) {
  return (
    <button class="season-toggle" aria-expanded={open} onClick={onToggle}>
      <Icon name={open ? 'open' : 'right'} />
      <span class="season-title"><strong>{title}</strong><span class="muted small">{line}</span></span>
      {children}
    </button>
  );
}

// Site is the name of a site, as a link to the page there if there is one.
export const Site = ({ name, url }) => url
  ? <a class="site" href={url} target="_blank" rel="noreferrer" title={`Open on ${name}`}>{name}<Icon name="link" size={14} /></a>
  : name;

const listed = (names) => names.length > 2 ? `${names.length} sites` : names.join(' and ');

// SearchStatus says how far a search is. children go beside it.
export function SearchStatus({ sites, waiting, failed, children }) {
  return (
    <div class="search-state">
      {waiting.length > 0 ? <span class="spinner" /> : <Icon name={failed.length ? 'warn' : 'check'} size={18} />}
      <span class="grow" role="status">{waiting.length > 0 ? `Still searching ${listed(waiting)}` : failed.length ? `No answer from ${listed(failed)}` : sites === 1 ? '1 site searched' : `All ${sites} sites searched`}</span>
      {children}
    </div>
  );
}
