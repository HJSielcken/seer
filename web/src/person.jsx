// The page of an actor or director: who they are, and the movies and series
// they act in or direct.
import { useLayoutEffect, useRef, useState } from 'preact/hooks';
import { useFetch, useParam } from './hooks.js';
import { Error, ExtLinks, Filters, HitCard, Poster, Skeleton } from './components.jsx';
import { Back } from './title.jsx';
import { day } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.person;
const roles = { acting: w.actedIn, directing: w.directed };
const jobs = { Acting: w.actor, Directing: w.director };

// personHref is the address of somebody's page, with what they did (acting or
// directing) to show first.
export const personHref = (id, role) => `#/person/${id}?show=${role}`;

// Biography shows the start of a long text, with the rest behind a button.
function Biography({ text }) {
  const p = useRef();
  const [long, setLong] = useState(false);
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => { if (!open) setLong(p.current.scrollHeight > p.current.clientHeight + 1); }, [text]);
  return (
    <div>
      <p ref={p} class={`biography ${open ? '' : 'short'}`}>{text}</p>
      {long && <button class="link" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? w.readLess : w.readMore}</button>}
    </div>
  );
}

export function Person({ id, from }) {
  const { data: p, error } = useFetch(`/tmdb/person/${id}`);
  const [show, setShow] = useParam('show', '', { replace: true });
  const back = <Back from={from} />;
  if (error && !p) return <section>{back}<Error error={error} /></section>;
  if (!p) return <Skeleton kind="title" />;
  const work = p.work.find((x) => x.role === show) || p.work[0];
  const withAge = (date) => (p.age ? fill(w.withAge, { day: day(date), age: p.age }) : day(date));
  const facts = [[w.born, p.birthday && (p.deathday ? day(p.birthday) : withAge(p.birthday))], [w.died, p.deathday && withAge(p.deathday)], [w.birthplace, p.birthplace]].filter((x) => x[1]);
  return (
    <section class="full person-page">
      {back}
      <div class="hero">
        <Poster path={p.profilePath} title={p.name} />
        <div class="hero-main">
          <h1>{p.name}</h1>
          {p.knownFor && <p class="tagline">{jobs[p.knownFor] || p.knownFor}</p>}
          {facts.length > 0 && <dl class="dates">{facts.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>}
          {p.biography && <Biography text={p.biography} />}
          <ExtLinks links={p.links} />
        </div>
      </div>
      {p.work.length > 1 ? <Filters bare label={w.roles} value={work.role} onChange={setShow} options={p.work.map((x) => [x.role, roles[x.role], x.titles.length])} />
        : work && <h2>{roles[work.role]}</h2>}
      {work ? <div class="grid">{work.titles.map((r) => <HitCard key={r.type + r.tmdbId} r={r} showType line={r.character} />)}</div>
        : <p class="muted">{fill(w.nothing, { name: p.name })}</p>}
    </section>
  );
}
