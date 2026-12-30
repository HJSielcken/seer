import { Fragment, render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { clearCache, isTitle, useFetch, useRefresh, useRoute } from './hooks.js';
import { api, session, can } from './api.js';
import { Home } from './home.jsx';
import { TVHome } from './tv-home.jsx';
import { Search } from './search.jsx';
import { Title } from './title.jsx';
import { Person } from './person.jsx';
import { Library } from './library.jsx';
import { Activity } from './activity.jsx';
import { Blocked } from './blocked.jsx';
import { Requests, Calendar, System } from './more.jsx';
import { Login } from './signin.jsx';
import { WideLogin, isWide } from './wide-signin.jsx';
import { Profile, Users, UserEdit } from './users.jsx';
import { Settings } from './settings.jsx';
import { Favorites } from './favorites.jsx';
import { Hidden } from './hidden.jsx';
import { Problems } from './problems.jsx';
import { Cleanup } from './cleanup.jsx';
import { Player } from './player.jsx';
import { FromPhone, useWaitForPhone, WatchOnTV } from './from-phone.jsx';
import { CastBars } from './remote.jsx';
import { Offline, startApp, turnOff } from './push.jsx';
import { Spinner } from './components.jsx';
import { Overlays, Modal } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { PaletteHost, openPalette } from './palette.jsx';
import { managers, visiblePages } from './commands.js';
import { finish, finishLabel, isLive } from './format.js';
import { reportTo } from './reporting.js';
import { startAhead } from './ahead.js';
import { startArrows } from './arrows.js';
import { useOpenHere } from './devices.jsx';
import { PlayerItem, PlayersHost } from './play-on.jsx';
import { SelectPicker } from './pick.jsx';
import { onTV } from './webos.js';
import { strings } from './strings.js';
import { initTheme, setTheme, useTheme } from './theme.js';
import './fonts.css';
import './style.css';
import './webos.css';

initTheme();
startApp();
startArrows();
startAhead();

function ThemeSwitch() {
  const { choice } = useTheme();
  return (
    <div class="theme" role="group" aria-label="Theme">
      {[['system', 'screen', 'Same as this device'], ['light', 'sun', 'Light'], ['dark', 'moon', 'Dark']].map(([v, i, l]) => (
        <button key={v} aria-pressed={choice === v} aria-label={l} title={l} onClick={() => setTheme(v)}><Icon name={i} /></button>
      ))}
    </div>
  );
}

const isActive = (route, p) => (p.includes('?') ? route.startsWith(p.split('?')[0]) && route.includes(p.split('?')[1]) : p === '/' ? /^\/(\?|$|discover)/.test(route) : route.startsWith(p));

// NavLink's count is [number, what it counts, quiet].
function NavLink({ page, route, count: [n, what, quiet] = [], onClick }) {
  const on = isActive(route, page.path);
  return (
    <a href={'#' + page.path} class={on ? 'on' : ''} aria-current={on ? 'page' : undefined} onClick={onClick}>
      <Icon name={page.icon} size={20} /><span class="label">{page.label}</span>
      {n > 0 && <span class={`count ${quiet ? 'quiet' : ''}`} title={`${n} ${what}`}>{n}<span class="sr"> {what}</span></span>}
    </a>
  );
}

// On a TV you come to watch, so its menu is short. The other pages are under More.
const tvPages = [
  { path: '/library?type=tv', label: strings.tv.series, icon: 'screen' },
  { path: '/library?type=movie', label: strings.tv.movies, icon: 'movie' },
];

// NextUp is the line at the bottom of the sidebar: what finishes first.
function NextUp({ downloads }) {
  const next = downloads.map((d) => ({ d, t: finish(d) })).filter((x) => x.t).sort((a, b) => a.t - b.t)[0];
  if (!next) return null;
  return <a class="nextup" href="#/downloads"><span>{next.d.mediaTitle || next.d.title} ready around</span><b>{finishLabel(next.t)}</b></a>;
}

// While you type on a phone the menu at the bottom makes room for the keyboard.
// It is back once the keyboard is gone, also when the field still has focus.
function useTyping() {
  const [typing, setTyping] = useState(false);
  useEffect(() => {
    const view = window.visualViewport;
    if (!view || !matchMedia('(pointer: coarse)').matches) return;
    const isField = (el) => el?.matches?.('textarea, input:not([type=checkbox], [type=radio], [type=range], [type=file], [type=color])');
    let full = view.height, width = view.width, up = false, timer;
    const settle = () => {
      if (view.width !== width) { width = view.width; full = view.height; up = false; } // turned
      full = Math.max(full, view.height);
      const open = view.height * view.scale < full - 120;
      if (open) { up = true; setTyping(true); return; }
      if (up || !isField(document.activeElement)) { up = false; setTyping(false); }
    };
    const focus = (e) => { if (isField(e.target)) { clearTimeout(timer); setTyping(true); } };
    // The keyboard takes a moment to leave, or stays for the next field.
    const blur = () => { clearTimeout(timer); timer = setTimeout(settle, 300); };
    view.addEventListener('resize', settle);
    addEventListener('focusin', focus);
    addEventListener('focusout', blur);
    return () => { clearTimeout(timer); view.removeEventListener('resize', settle); removeEventListener('focusin', focus); removeEventListener('focusout', blur); };
  }, []);
  return typing;
}

function Shell({ route, auth, logout, children }) {
  const [more, setMore] = useState(''); // the sheet on phones: open, or leaving while it slides out
  const closeMore = () => { setMore('leaving'); setTimeout(() => setMore((m) => (m === 'leaving' ? '' : m)), 200); };
  const { data: waiting } = useFetch(can('manage_requests') ? '/requests?status=pending' : null, 60000);
  const { data: dls } = useFetch(can('manage_downloads') ? '/downloads?status=downloading,queued' : null, 5000);
  const { data: problems } = useFetch(can('manage_library') ? '/problems?status=open' : null, 60000);
  const downloads = (dls || []).filter(isLive);
  const typing = useTyping();
  const count = (p) => (p.path === '/requests' ? [waiting?.length || 0, 'waiting for approval']
    : p.path === '/problems' ? [problems?.length || 0, 'open']
    : p.path === '/downloads' ? [downloads.length, 'downloading', true] : undefined);
  const pages = visiblePages();
  // Five fit on a phone, with More. How many requests wait for you
  // shows at More when Requests isn't one of them.
  const tabs = onTV ? [pages[0], ...tvPages, ...['/favorites', '/search'].map((p) => pages.find((x) => x.path === p))] : ['/', '/library', '/search', can('manage_downloads') ? '/downloads' : '/requests'].map((p) => pages.find((x) => x.path === p));
  const rest = pages.filter((p) => !tabs.includes(p));
  const inMore = rest.reduce((n, p) => n + (count(p)?.[0] || 0), 0);
  const account = auth.loginRequired && (
    <div class="account">
      <a href="#/profile" class={route.startsWith('/profile') ? 'on' : ''} title="My settings" onClick={closeMore}><Icon name="user" size={20} /><span class="label">{auth.user.name}</span></a>
      <button class="icon" onClick={logout} aria-label="Sign out" title="Sign out"><Icon name="out" /></button>
    </div>
  );
  const moreButton = (
    <button class={rest.some((p) => !tabs.some((t) => isActive(route, t.path)) && isActive(route, p.path)) || route.startsWith('/profile') ? 'on' : ''} aria-expanded={more === 'open'} onClick={() => setMore('open')}>
      <Icon name="more" size={20} /><span class="label">More</span>
      {inMore > 0 && <span class="count">{inMore}</span>}
    </button>
  );
  return (
    <div class={`shell ${typing ? 'typing' : ''}`}>
      <a class="skip" href="#main" onClick={(e) => { e.preventDefault(); document.querySelector('main').focus(); }}>Skip to content</a>
      <aside class="side">
        <a class="logo" href="#/">seer</a>
        <nav aria-label="Pages">
          {onTV ? <>{tabs.map((p) => <NavLink key={p.path} page={p} route={route} />)}{moreButton}</> : (managers() ? [['Watch', pages.filter((p) => !p.manage)], ['Manage', pages.filter((p) => p.manage)]] : [['', pages]]).map(([name, list]) => (
            <Fragment key={name}>
              {name && <span class="nav-group">{name}</span>}
              {list.map((p) => <NavLink key={p.path} page={p} route={route} count={count(p)} />)}
            </Fragment>
          ))}
        </nav>
        {!onTV && <div class="side-end">
          {can('manage_downloads') && <NextUp downloads={downloads} />}
          <ThemeSwitch />
          <PlayerItem />
          {account}
        </div>}
      </aside>
      <main tabindex={-1}>{children}</main>
      {(can('cast') || can('watch')) && !onTV && <CastBars />}
      <nav class="tabbar" aria-label="Pages">
        {tabs.map((p) => <NavLink key={p.path} page={p} route={route} count={count(p)} />)}
        {moreButton}
      </nav>
      {more && (
        <Modal label="More" class={`sheet ${more}`} onClose={closeMore}>
          <div class="sheet-head"><h2>More</h2><button class="icon plain" aria-label="Close" onClick={closeMore}><Icon name="x" /></button></div>
          <nav aria-label="More pages">
            {rest.map((p) => <NavLink key={p.path} page={p} route={route} count={count(p)} onClick={closeMore} />)}
            {!onTV && <button onClick={() => { closeMore(); openPalette('command'); }}><Icon name="terminal" size={20} /><span class="label">Commands</span></button>}
          </nav>
          <ThemeSwitch />
          <PlayerItem onOpen={closeMore} />
          {account}
        </Modal>
      )}
    </div>
  );
}

function App() {
  const { route, from, root } = useRoute();
  const [auth, setAuth] = useState(null); // {user, loginRequired, jellyfin} or {needLogin}
  const load = () => api.get('/auth/me').then(
    (a) => { reportTo(a.sentryDsn); session.user = a.user; session.streams = !!a.streams; setAuth(a.user ? a : { ...a, needLogin: true }); },
    (e) => { session.user = null; setAuth({ needLogin: true, offline: e instanceof TypeError }); }, // fetch throws one without a connection
  );
  useEffect(() => { session.onUnauthorized = () => { session.user = null; clearCache(); setAuth({ needLogin: true }); }; load(); }, []);
  // Permissions can change while seer is open.
  useRefresh(() => {
    if (!auth?.user) return;
    api.get('/auth/me').then((a) => {
      if (!session.user) return;
      session.user = a.user;
      session.streams = !!a.streams;
      setAuth((old) => (!a.user ? { ...a, needLogin: true } : JSON.stringify(a) === JSON.stringify(old) ? old : a));
    }, () => {});
  });
  useWaitForPhone(onTV && !!auth?.user && can('watch') && !/^\/(from-phone|watch)\//.test(route)); // WatchOnTV does it by itself
  useOpenHere(!onTV && !!auth?.user && can('watch'));
  if (!auth) return <div class="boot"><Spinner /></div>;
  if (auth.offline) return <Offline onRetry={load} />;
  if (auth.needLogin) { const SignIn = isWide() ? WideLogin : Login; return <SignIn jellyfin={auth.jellyfin !== false} onDone={() => load()} />; }
  const me = auth.user;
  const setMe = (u) => { session.user = u; setAuth({ ...auth, user: u }); };
  const logout = async () => { await turnOff(); await api.post('/auth/logout'); session.user = null; clearCache(); setAuth({ needLogin: true }); };

  let page, m;
  if (onTV && (m = route.match(/^\/from-phone\/(\w+)$/))) return <><FromPhone key={m[1]} id={m[1]} /><Overlays /><SelectPicker /></>;
  if ((m = route.match(/^\/watch\/(\d+)\/(\d+)\/(\d+)/)) && can('watch')) {
    const query = new URLSearchParams(route.split('?')[1]), at = query.get('at');
    const Watch = onTV ? WatchOnTV : Player;
    return <><Watch key={route} mediaId={Number(m[1])} season={Number(m[2])} episode={Number(m[3])} at={at ? Number(at) : undefined} move={query.get('move') || undefined} /><Overlays />{onTV && <SelectPicker />}</>;
  }
  if ((m = route.match(/^\/watch\/stream\/(\w+)/)) && can('watch')) {
    const query = new URLSearchParams(route.split('?')[1]), at = query.get('at');
    const Watch = onTV ? WatchOnTV : Player;
    return <><Watch key={route} stream={m[1]} at={at ? Number(at) : undefined} move={query.get('move') || undefined} /><Overlays />{onTV && <SelectPicker />}</>;
  }
  if ((m = route.match(/^\/tmdb\/(movie|tv)\/(\d+)/))) page = <Title key={route} type={m[1]} tmdbId={Number(m[2])} from={from} />;
  else if ((m = route.match(/^\/media\/(\d+)/))) page = <Title key={route} mediaId={Number(m[1])} from={from} />;
  else if ((m = route.match(/^\/person\/(\d+)/))) page = <Person key={m[1]} id={Number(m[1])} from={from} />;
  else if (route.startsWith('/search')) page = <Search route={route} initial={new URLSearchParams(route.split('?')[1]).get('q')} />;
  else if (route.startsWith('/library')) page = <Library key={onTV && new URLSearchParams(route.split('?')[1]).get('type')} />;
  else if (route.startsWith('/favorites')) page = <Favorites />;
  else if (route.startsWith('/requests')) page = <Requests />;
  else if (route.startsWith('/problems')) page = <Problems />;
  else if (route.startsWith('/cleanup') && can('manage_library')) page = <Cleanup />;
  else if (route.startsWith('/calendar')) page = <Calendar />;
  else if (route.startsWith('/profile/hidden')) page = <Hidden />;
  else if (route.startsWith('/profile')) page = <Profile me={me} onMe={setMe} />;
  else if ((m = route.match(/^\/users\/(.+)/)) && can('manage_users')) page = <UserEdit key={route} id={decodeURIComponent(m[1])} />;
  else if (route.startsWith('/users') && can('manage_users')) page = <Users />;
  else if (route.startsWith('/downloads/blocked') && can('manage_downloads')) page = <Blocked />;
  else if (route.startsWith('/downloads') && can('manage_downloads')) page = <Activity />;
  else if (route.startsWith('/system') && can('manage_settings')) page = <System />;
  else if (route.startsWith('/settings') && can('manage_settings')) page = <Settings section={route.split('/')[2] || ''} />;
  else page = onTV ? <TVHome /> : <Home />;
  // A title or a person belongs to the page you found it on.
  const nav = isTitle(route) ? root || (route.startsWith('/media') ? '/library' : '/search') : route;
  return (
    <>
      <Shell route={nav} auth={auth} logout={logout}>{page}</Shell>
      <PaletteHost me={me} loginRequired={auth.loginRequired} logout={logout} />
      {(can('cast') || can('watch')) && !onTV && <PlayersHost />}
      <Overlays />
      {onTV && <SelectPicker />}
    </>
  );
}

// Drawing with the fonts in place keeps the text from jumping when they arrive.
const fonts = ['800 1em "Barlow Condensed"', '700 1em "Barlow Condensed"', '400 1em Inter'].map((f) => document.fonts.load(f));
Promise.race([Promise.allSettled(fonts), new Promise((r) => setTimeout(r, 500))]).then(() => render(<App />, document.getElementById('app')));
