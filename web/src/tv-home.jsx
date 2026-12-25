// Home on a TV: what you were watching, then the newest series and movies.
// Requesting and planning are for a phone; here they are under Search and More.
import { useFetch } from './hooks.js';
import { Card, Error, Scroller, Skeleton } from './components.jsx';
import { isPlayable } from './library-menu.jsx';
import { ContinueWatching, useContinue } from './watching.jsx';
import { strings } from './strings.js';

const w = strings.tv;

function Newest({ title, all, href, items }) {
  if (!items.length) return null;
  return (
    <div class="row-section">
      <h2>{title}</h2>
      <Scroller name={href}>
        {items.slice(0, 12).map((m) => <Card key={m.id} href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} year={m.year} type={m.type} hideType />)}
        <a class="card see-all" href={href}><span class="poster empty"><span>{all}</span></span></a>
      </Scroller>
    </div>
  );
}

export function TVHome() {
  const going = useContinue();
  const { data, error } = useFetch('/library', 60000);
  const items = (data || []).filter(isPlayable); // the newest comes first
  return (
    <section class="full tv-home">
      <h1 class="sr">Home</h1>
      <ContinueWatching {...going} />
      <Error error={error} />
      {!data && !error && <Skeleton kind="grid" n={6} />}
      <Newest title={w.newSeries} all={w.allSeries} href="#/library?type=tv" items={items.filter((m) => m.type === 'tv')} />
      <Newest title={w.newMovies} all={w.allMovies} href="#/library?type=movie" items={items.filter((m) => m.type === 'movie')} />
      {data && !items.length && <p class="muted">{w.nothing}</p>}
    </section>
  );
}
