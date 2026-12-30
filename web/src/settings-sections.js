// Sections of Settings. terms are the names of the settings inside,
// for the find field there and for the command palette.
import { strings } from './strings.js';

const w = strings.settings;
const f = strings.form;
export const GROUPS = { downloads: w.groupDownloads, watching: w.groupWatching, people: w.groupPeople, seer: w.groupSeer };

export const SECTIONS = [
  { key: 'quality', group: 'downloads', label: 'Quality',
    terms: ['Movie resolutions', 'Series resolutions', 'Minimum seeders', 'Movie size', 'Episode size', 'Size per hour', 'Good size per resolution', 'Preferred words', 'Blocked words', 'x265 HEVC', 'Wait for the digital release', 'Days after the cinema release', 'Search for missing titles', 'Accepted languages', 'Dubs', 'Auto-upgrade', 'Better versions', 'Check for new downloads'] },
  { key: 'indexers', group: 'downloads', label: 'Indexers',
    terms: ['YTS', 'EZTV', 'The Pirate Bay', 'LimeTorrents', '1337x', 'RuTracker', 'FlareSolverr', 'Byparr', 'Cloudflare', 'Torznab', 'Jackett', 'Prowlarr', 'Base URL'] },
  { key: 'qbittorrent', group: 'downloads', label: 'qBittorrent',
    terms: ['URL', 'Username', 'Password', 'Movie category', 'Series category', 'Movies download folder', 'Series download folder'] },
  { key: 'import', group: 'downloads', label: 'Library and import',
    terms: ['Movies library', 'Series library', 'Different paths per app', 'Path mapping', 'Rename files', 'Delete the download after import', 'Blocked file extensions', 'Stuck downloads', 'Free disk space'] },
  { key: 'subtitles', group: 'downloads', label: 'Subtitles',
    terms: ['Find subtitles after import', 'Languages', 'English', 'Dutch', 'SubVault', 'Gestdown', 'Addic7ed', 'YIFY Subtitles', 'OpenSubtitles API key', 'Username', 'Password', 'Hearing-impaired (HI) tags', 'Better match'] },
  { key: 'jellyfin', group: 'watching', label: 'Jellyfin',
    terms: ['URL', 'API key', 'Public URL for links', 'Import library now'] },
  { key: 'play', group: 'watching', label: w.play,
    terms: ['Chromecast', 'Cast', strings.users.castName, f.tvs, f.castOn, f.tvMissing, f.tvAddresses, f.castApp, f.streamsOn, f.streamsMore, f.streamsBuffer, f.streamsMost, f.streamsLimits, f.streamsPort] },
  { key: 'users', group: 'people', label: 'Users',
    terms: ['Default permissions', 'Requests per week', 'Weekly limit', 'Who may sign in', 'Auto-approve', 'Manage settings', 'Manage users'] },
  { key: 'email', group: 'people', label: 'Email',
    terms: ['Enable email notifications', 'SMTP host', 'Port', 'Username', 'Password', 'SMTPS', 'TLS', 'Certificate errors', 'From address', 'Test email'] },
  { key: 'webhooks', group: 'people', label: 'Webhooks',
    terms: ['Discord', 'ntfy', 'Gotify', 'JSON', 'Token', 'Events'] },
  { key: 'general', group: 'seer', label: 'General',
    terms: ['Public URL', 'Address for links in emails and webhooks', 'Backup', 'Restore a backup'] },
  { key: 'tmdb', group: 'seer', label: 'TMDB',
    terms: ['API key', 'Read access token', 'Language', 'Region'] },
  { key: 'arr', group: 'seer', label: 'Sonarr and Radarr',
    terms: ['Import from Sonarr', 'Import from Radarr', 'Monitored', 'Quality profiles', 'Blocked downloads', 'Migrate'] },
  { key: 'claude', group: 'seer', label: 'Claude',
    terms: ['Let Claude use seer', 'MCP server', 'Connector address', 'Connected apps', 'Disconnect'] },
];
