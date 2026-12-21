import { render } from 'preact';
import { useRoute } from './hooks.js';
import { Discover, Details, Library, Media, Activity } from './pages.jsx';
import { Settings } from './settings.jsx';
import './style.css';

const nav = [
  ['/', 'Discover', '🔍'],
  ['/library', 'Library', '🎬'],
  ['/activity', 'Activity', '⬇'],
  ['/settings', 'Settings', '⚙'],
];

function App() {
  const route = useRoute();
  let page, m;
  if ((m = route.match(/^\/tmdb\/(movie|tv)\/(\d+)/))) page = <Details key={route} type={m[1]} id={m[2]} />;
  else if ((m = route.match(/^\/media\/(\d+)/))) page = <Media key={route} id={m[1]} />;
  else if (route.startsWith('/library')) page = <Library />;
  else if (route.startsWith('/activity')) page = <Activity />;
  else if (route.startsWith('/settings')) page = <Settings />;
  else page = <Discover />;
  const active = (p) => (p === '/' ? route === '/' || route.startsWith('/tmdb') : route.startsWith(p) || (p === '/library' && route.startsWith('/media')));
  return (
    <>
      <header>
        <a class="logo" href="#/">seer</a>
        <nav>
          {nav.map(([p, l, i]) => (
            <a key={p} href={'#' + p} class={active(p) ? 'on' : ''}><span class="icon">{i}</span><span class="label">{l}</span></a>
          ))}
        </nav>
      </header>
      <main>{page}</main>
    </>
  );
}

render(<App />, document.getElementById('app'));
