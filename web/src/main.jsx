import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { useRoute } from './hooks.js';
import { api, session, can } from './api.js';
import { Discover, Details, Library, Media, Activity } from './pages.jsx';
import { Requests, Calendar, System, Login, Profile, Users, UserEdit } from './more.jsx';
import { Settings } from './settings.jsx';
import { Spinner } from './components.jsx';
import './style.css';

const nav = [
  ['/', 'Discover', '🔍'],
  ['/library', 'Library', '🎬'],
  ['/requests', 'Requests', '🙋'],
  ['/calendar', 'Calendar', '📅'],
  ['/activity', 'Activity', '⬇', 'manage_downloads'],
  ['/users', 'Users', '👥', 'manage_users'],
  ['/system', 'System', '🩺', 'manage_settings'],
  ['/settings', 'Settings', '⚙', 'manage_settings'],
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
  else if (route.startsWith('/requests')) page = <Requests />;
  else if (route.startsWith('/calendar')) page = <Calendar />;
  else if (route.startsWith('/profile')) page = <Profile me={me} onMe={setMe} />;
  else if ((m = route.match(/^\/users\/(.+)/)) && can('manage_users')) page = <UserEdit key={route} id={decodeURIComponent(m[1])} />;
  else if (route.startsWith('/users') && can('manage_users')) page = <Users />;
  else if (route.startsWith('/activity') && can('manage_downloads')) page = <Activity />;
  else if (route.startsWith('/system') && can('manage_settings')) page = <System />;
  else if (route.startsWith('/settings') && can('manage_settings')) page = <Settings />;
  else page = <Discover />;
  const active = (p) => (p === '/' ? route === '/' || route.startsWith('/tmdb') : route.startsWith(p) || (p === '/library' && route.startsWith('/media')));
  return (
    <>
      <header>
        <a class="logo" href="#/">seer</a>
        <nav>
          {nav.filter(([, , , perm]) => !perm || can(perm)).map(([p, l, i]) => (
            <a key={p} href={'#' + p} class={active(p) ? 'on' : ''}><span class="icon">{i}</span><span class="label">{l}</span></a>
          ))}
        </nav>
        {auth.loginRequired && (
          <div class="who">
            <a class={`small ${route.startsWith('/profile') ? 'on' : ''}`} href="#/profile" title="My settings">{me.name}</a>
            <button class="small ghost" onClick={logout}>Sign out</button>
          </div>
        )}
      </header>
      <main>{page}</main>
    </>
  );
}

render(<App />, document.getElementById('app'));
