// The commands of the palette (Ctrl+Shift+K): pages, app-wide actions and
// whatever the open page adds with useCommands.
import { useEffect } from 'preact/hooks';
import { api, can } from './api.js';
import { isLive } from './format.js';
import { ask, toast } from './dialog.jsx';
import { setTheme } from './theme.js';
import { strings } from './strings.js';
import { openPlayers } from './play-on.jsx';
import { onTV } from './webos.js';
import { SECTIONS } from './settings-sections.js';

export const pages = [
  { path: '/', label: 'Home', icon: 'home', words: 'continue watching this week discover popular' },
  { path: '/library', label: 'Library', icon: 'library', words: 'movies series missing searching' },
  { path: '/favorites', label: strings.pages.favorites, icon: 'heart', words: 'favourites liked loved starred' },
  { path: '/search', label: 'Search', icon: 'search', words: 'find request' },
  { path: '/calendar', label: 'Calendar', icon: 'calendar', words: 'upcoming episodes releases' },
  // From here on it is about getting and keeping things.
  { path: '/requests', label: 'Requests', icon: 'requests', manage: true, words: 'approve decline' },
  { path: '/problems', label: 'Problems', icon: 'warn', manage: true, words: 'report audio subtitles video broken' },
  { path: '/downloads', label: 'Downloads', icon: 'activity', manage: true, perm: 'manage_downloads', words: 'activity torrents history queue' },
  { path: '/cleanup', label: 'Clean up', icon: 'trash', manage: true, perm: 'manage_library', words: 'disk space watched delete old unused' },
  { path: '/users', label: 'Users', icon: 'users', manage: true, perm: 'manage_users', words: 'people permissions' },
  { path: '/system', label: 'System', icon: 'system', manage: true, perm: 'manage_settings', words: 'status logs indexers storage health' },
  { path: '/settings', label: 'Settings', icon: 'settings', manage: true, perm: 'manage_settings', words: 'preferences options' },
];
// managers have pages in both groups.
export const managers = () => can('manage_library') || can('manage_settings') || can('manage_downloads');
export const visiblePages = () => pages.filter((p) => !p.perm || can(p.perm));

const go = (path) => () => { location.hash = '#' + path; };

// eachDownload runs one torrent action on every download of a list.
export async function eachDownload(list, action) {
  const res = await Promise.allSettled(list.map((d) => api.post(`/downloads/${d.id}/${action}`)));
  const failed = res.filter((r) => r.status === 'rejected').length;
  const verb = action === 'pause' ? 'paused' : 'resumed';
  if (!list.length) toast('Nothing is downloading.');
  else if (failed) toast(`${failed} of ${list.length} downloads could not be ${verb}.`, true);
  else toast(`${list.length} download${list.length === 1 ? '' : 's'} ${verb}.`);
}
export const allDownloads = async (action) => eachDownload((await api.get('/downloads')).filter((d) => isLive(d) && d.status !== 'completed'), action);

const context = new Set();

// useCommands offers commands while the calling page is open.
export function useCommands(list) {
  useEffect(() => {
    context.add(list);
    return () => context.delete(list);
  });
}

export function allCommands({ me, loginRequired, logout }) {
  const settings = can('manage_settings');
  return [
    ...[...context].flat().filter(Boolean).map((c) => ({ group: 'On this page', ...c })),
    ...visiblePages().map((p) => ({ group: 'Go to', label: p.label, icon: p.icon, words: p.words, run: go(p.path) })),
    loginRequired && { group: 'Go to', label: 'My settings', icon: 'user', words: `profile email notifications ${me.name}`, run: go('/profile') },
    { group: 'Go to', label: strings.hidden.title, icon: 'hide', words: 'blocklist hide unhide show again', run: go('/profile/hidden') },
    can('manage_downloads') && { group: 'Go to', label: 'Blocked downloads', icon: 'x', words: 'blocklist unblock', run: go('/downloads/blocked') },
    can('cast') && !onTV && { group: 'Do', label: strings.play.choosePlayer, icon: 'cast', words: 'cast chromecast tv connect player', run: () => openPlayers() },
    can('manage_downloads') && { group: 'Do', label: 'Pause all downloads', icon: 'pause', run: () => allDownloads('pause') },
    can('manage_downloads') && { group: 'Do', label: 'Resume all downloads', icon: 'play', run: () => allDownloads('resume') },
    settings && { group: 'Do', label: 'Import library from Jellyfin', icon: 'refresh', words: 'sync scan', run: async () => { await api.post('/jellyfin/sync'); toast('Jellyfin import started.'); } },
    settings && { group: 'Do', label: 'Test all indexers', icon: 'system', run: async () => { toast('Testing indexers…'); await api.post('/indexers/test'); toast('Indexers tested. Results are on the System page.'); } },
    can('manage_users') && { group: 'Do', label: 'Import users from Jellyfin', icon: 'users', run: async () => { const r = await api.post('/users/import'); toast(`${r.users} users imported.`); } },
    { group: 'Look', label: 'Use the light theme', icon: 'sun', words: 'colour appearance mode', run: () => setTheme('light') },
    { group: 'Look', label: 'Use the dark theme', icon: 'moon', words: 'colour appearance mode night', run: () => setTheme('dark') },
    { group: 'Look', label: 'Follow the system theme', icon: 'screen', words: 'auto colour appearance mode', run: () => setTheme('system') },
    ...(settings ? SECTIONS.map((s) => ({ group: 'Settings', label: s.label, icon: 'settings', words: `settings ${s.terms.join(' ')}`, run: go(`/settings/${s.key}`) })) : []),
    loginRequired && { group: 'Account', label: 'Sign out', icon: 'out', words: 'log out logout', run: async () => { if (await ask({ title: 'Sign out of seer?', options: [{ label: 'Sign out', value: true, kind: 'primary' }] })) logout(); } },
  ].filter(Boolean);
}
