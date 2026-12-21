import { img } from './api.js';

const labels = {
  available: 'Available', partial: 'Partial', downloading: 'Downloading',
  wanted: 'Requested', unmonitored: 'In library',
};

export function Badge({ status }) {
  if (!status) return null;
  return <span class={`badge ${status}`}>{labels[status] || status}</span>;
}

export function Poster({ path, title }) {
  const src = img(path);
  return src ? <img class="poster" src={src} alt={title} loading="lazy" /> : <div class="poster empty">{title}</div>;
}

export function Rating({ value }) {
  if (!value) return null;
  return <span class="rating">★ {value.toFixed(1)}</span>;
}

export function Card({ href, poster, title, year, type, status, rating, hideType }) {
  return (
    <a class="card" href={href}>
      <Poster path={poster} title={title} />
      <div class="card-badges">
        {!hideType ? <span class="badge type">{type === 'tv' ? 'Series' : 'Movie'}</span> : <span />}
        <Badge status={status} />
      </div>
      <div class="card-title">{title}</div>
      <div class="muted small card-meta">{year || ''} <Rating value={rating} /></div>
    </a>
  );
}

export function ExtLinks({ links }) {
  if (!links) return null;
  return (
    <div class="links">
      {links.jellyfin && <a class="button small jf" href={links.jellyfin} target="_blank" rel="noreferrer">▶ Open in Jellyfin</a>}
      {links.tmdb && <a class="button small" href={links.tmdb} target="_blank" rel="noreferrer">TMDB</a>}
      {links.imdb && <a class="button small" href={links.imdb} target="_blank" rel="noreferrer">IMDb</a>}
    </div>
  );
}

export function Error({ error }) {
  if (!error) return null;
  return <div class="error">{error.message || String(error)}</div>;
}

export function Spinner() {
  return <div class="spinner" aria-label="Loading" />;
}

export function Progress({ value }) {
  return <div class="progress"><div style={{ width: `${Math.round(value * 100)}%` }} /></div>;
}
