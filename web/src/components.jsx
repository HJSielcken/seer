import { img } from './api.js';
import { Icon } from './icons.jsx';

const labels = {
  available: 'Ready', partial: 'Not complete', downloading: 'Downloading',
  wanted: 'Requested', unmonitored: 'Not monitored', pending: 'Waiting for approval', declined: 'Declined',
};

export function Badge({ status }) {
  if (!status) return null;
  return <span class={`tag ${status}`}>{labels[status] || status}</span>;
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

export function Card({ href, poster, title, year, type, status, rating, hideType }) {
  return (
    <a class="card" href={href}>
      <Poster path={poster} title={title} decorative />
      <span class="card-title" title={title}>{title}</span>
      <span class="card-meta muted small">
        <span>{[year, !hideType && typeName(type)].filter(Boolean).join(' · ')}</span><Rating value={rating} />
      </span>
      <Badge status={status} />
    </a>
  );
}

export function HitCard({ r, showType }) {
  return <Card href={`#/tmdb/${r.type}/${r.tmdbId}`} poster={r.posterPath} title={r.title} year={r.year} type={r.type}
    status={r.status} rating={r.voteAverage} hideType={!showType} />;
}

// recommendedTitle heads what search shows before anything is typed.
export const recommendedTitle = (d) => (d.personal ? 'Recommended for you' : 'Popular this week');

// ExtLinks are the pages of a title on other sites.
export function ExtLinks({ links }) {
  return (
    <p class="ext-links">
      {links?.tmdb && <a href={links.tmdb} target="_blank" rel="noreferrer">TMDB<Icon name="link" size={14} /></a>}
      {links?.imdb && <a href={links.imdb} target="_blank" rel="noreferrer">IMDb<Icon name="link" size={14} /></a>}
    </p>
  );
}

export function Error({ error }) {
  if (!error) return null;
  return <div class="error" role="alert">{error.message || String(error)}</div>;
}

export function Spinner() {
  return <div class="spinner" role="status" aria-label="Loading" />;
}

// Skeleton takes the place of a page or list while it loads for the first
// time. kind: grid, rows, ranked or title (a title page).
export function Skeleton({ kind, n = 8 }) {
  if (kind === 'title') {
    return (
      <div role="status" aria-label="Loading">
        <div class="backdrop skel" />
        <div class="hero over"><div class="poster skel" /><div class="hero-main"><h1 class="skel">&nbsp;</h1><p class="skel" /><p class="skel" /><p class="skel" /></div></div>
      </div>
    );
  }
  return <div class={`skels ${kind}`} role="status" aria-label="Loading">{Array.from({ length: n }, (_, i) => <i key={i} class="skel" />)}</div>;
}

export function Progress({ value }) {
  return <div class="progress"><div style={{ width: `${Math.round(value * 100)}%` }} /></div>;
}

// Seg is a switch between a few views. options: [value, label, icon?][]
export function Seg({ value, options, onChange, label }) {
  return (
    <div class="seg" role="group" aria-label={label}>
      {options.map(([v, l, i]) => (
        <button key={v} aria-pressed={value === v} onClick={() => onChange(v)}>{i && <Icon name={i} size={16} />}{l}</button>
      ))}
    </div>
  );
}

// Counts are the big numbers that filter a list. options: [value, label, n][]
export function Counts({ value, options, onChange, label }) {
  return (
    <div class="counts" role="group" aria-label={label}>
      {options.map(([v, l, n]) => (
        <button key={v} aria-pressed={value === v} onClick={() => onChange(v)}><b>{n ?? '–'}</b><span>{l}</span></button>
      ))}
    </div>
  );
}

// Filters is a list of views that says how much is in each. It stands in the
// column on the right, or in a row above the list where there is no room.
// options: [value, label, n?][]
export function Filters({ value, options, onChange, label }) {
  return (
    <div class="filters">
      <h3>{label}</h3>
      <div role="group" aria-label={label}>
        {options.map(([v, l, n]) => (
          <button key={v} aria-pressed={value === v} onClick={() => onChange(v)}><span>{l}</span>{n != null && <b>{n}</b>}</button>
        ))}
      </div>
    </div>
  );
}

export function Check({ label, checked, onChange, disabled }) {
  return (
    <label class="check"><input type="checkbox" checked={!!checked} disabled={disabled} onChange={() => onChange(!checked)} /><span>{label}</span></label>
  );
}

const qualities = [['2160p'], ['2160p', '1080p'], ['1080p'], ['1080p', '720p'], ['720p'], ['720p', '480p']];

// QualitySelect picks the resolutions of one title or profile, best first. An
// empty list follows the quality settings, shown when defaults is given.
export function QualitySelect({ value, onChange, defaults, disabled }) {
  const cur = value || [];
  const key = (l) => l.join(', then ');
  const list = !cur.length || qualities.some((l) => key(l) === key(cur)) ? qualities : [cur, ...qualities];
  return (
    <select value={key(cur)} disabled={disabled} onChange={(e) => onChange(list.find((l) => key(l) === e.currentTarget.value) || [])}>
      <option value="">As in Settings{defaults?.length ? ` (${key(defaults)})` : ''}</option>
      {list.map((l) => <option key={key(l)} value={key(l)}>{l.length === 1 ? `Only ${l[0]}` : key(l)}</option>)}
    </select>
  );
}

// Drawer is a heading that opens and closes the part under it.
export function Drawer({ title, open, onToggle, children, small }) {
  return (
    <div class={`drawer ${small ? 'small-drawer' : ''}`}>
      <button class="drawer-head" aria-expanded={open} onClick={onToggle}><Icon name={open ? 'open' : 'right'} size={small ? 14 : 18} />{title}</button>
      {open && children}
    </div>
  );
}
