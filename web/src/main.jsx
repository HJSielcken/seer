import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { useRoute } from './hooks.js';
import { api, session } from './api.js';
import { Discover, Details, Library, Media, Activity } from './pages.jsx';
import { Requests, Calendar, System, Login } from './more.jsx';
import { Settings } from './settings.jsx';
import { Spinner } from './components.jsx';
import './style.css';

const nav = [
  ['/', 'Discover', '🔍'],
  ['/library', 'Library', '🎬'],
  ['/requests', 'Requests', '🙋'],
  ['/calendar', 'Calendar', '📅'],
  ['/activity', 'Activity', '⬇', true],
  ['/system', 'System', '🩺', true],
  ['/settings', 'Settings', '⚙', true],
];

function App() {
  const route = useRoute();
  const [auth, setAuth] = useState(null); // {user, loginRequired, jellyfin} or {needLogin}
  const load = () => api.get('/auth/me').then(
    (a) => { session.user = a.user; setAuth(a.user ? a : { ...a, needLogin: true }); },
    () => { session.user = null; setAuth({ needLogin: true }); },
  );
  useEffect(() => { session.onUnauthorized = () => { session.user = null; setAuth({ needLogin: true }); }; load(); }, []);
  if (!auth) return <Spinner />;
  if (auth.needLogin) return <Login jellyfin={auth.jellyfin !== false} onDone={() => load()} />;
  const me = auth.user;
  const setMe = (u) => { session.user = u; setAuth({ ...auth, user: u }); };
  const logout = async () => { await api.post('/auth/logout'); session.user = null; setAuth({ needLogin: true }); };

  let page, m;
  if ((m = route.match(/^\/tmdb\/(movie|tv)\/(\d+)/))) page = <Details key={route} type={m[1]} id={m[2]} />;
  else if ((m = route.match(/^\/media\/(\d+)/))) page = <Media key={route} id={m[1]} />;
  else if (route.startsWith('/library')) page = <Library />;
  else if (route.startsWith('/requests')) page = <Requests me={me} onMe={setMe} />;
  else if (route.startsWith('/calendar')) page = <Calendar />;
  else if (route.startsWith('/activity') && me.admin) page = <Activity />;
  else if (route.startsWith('/system') && me.admin) page = <System />;
  else if (route.startsWith('/settings') && me.admin) page = <Settings />;
  else page = <Discover />;
  const active = (p) => (p === '/' ? route === '/' || route.startsWith('/tmdb') : route.startsWith(p) || (p === '/library' && route.startsWith('/media')));
  return (
    <>
      <header>
        <a class="logo" href="#/">seer</a>
        <nav>
          {nav.filter(([, , , admin]) => !admin || me.admin).map(([p, l, i]) => (
            <a key={p} href={'#' + p} class={active(p) ? 'on' : ''}><span class="icon">{i}</span><span class="label">{l}</span></a>
          ))}
        </nav>
        {auth.loginRequired && (
          <div class="who">
            <span class="muted small">{me.name}</span>
            <button class="small ghost" onClick={logout}>Sign out</button>
          </div>
        )}
      </header>
      <main>{page}</main>
    </>
  );
}

render(<App />, document.getElementById('app'));
