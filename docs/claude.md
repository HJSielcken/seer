# Claude

Let Claude look into seer and do things in it.

seer has an MCP server, so [Claude](https://claude.ai) can use it: to find out
why something did or didn't download, and to find, add and download titles.

1. Turn on **Let Claude use seer** under Settings → Claude. It is off by default.
2. In Claude, open Settings → Connectors and add a custom connector with
   `https://<your seer>/mcp`. claude.ai has to reach seer over https, from the
   internet. For Claude Code: `claude mcp add --transport http seer https://<your seer>/mcp`.
3. Sign in with your seer account on the page that opens. Only administrators
   can connect it.

What it can do:

- **Look**: status, logs, history, settings, library, downloads, torrents and
  their files, requests, blocked releases, the files Jellyfin has for a title
  and whether seer can reach them, the library folders, and anything TMDB knows.
- **Explain**: what each indexer answered, how long it took (also in
  FlareSolverr), how fast each was over the last 1000 searches, and why seer picks or rejects a release for a title.
- **Check a video**: reads a file of the library, or a part of it such as 32:00
  to 34:00, decodes the picture and the sound, and tells at which times
  something is damaged, missing or cut off. A whole file can take as long as
  half an hour or more, and goes on by itself; ask again to see how far it is. Small
  damage in a picture can go unnoticed, and a file without problems can still
  be one that a TV can't play.
- **Find**: popular, new, coming, recommended and related titles.
- **Edit subtitles**: read the lines of a subtitle, replace words in an episode
  or a whole season at once, in the subtitle that players show or in every one of that
  language, and rewrite or take out single lines. It can also read a
  complete file and write one back, with other times or lines too. Ask for
  something like "give all names in season 1 of The Wire a capital". It can show
  what would change first, and put the original back. A video that plays
  [shows the change](subtitles.md#editing-subtitles) while you watch.
- **Do**: add titles, search again, start one of the downloads found, cancel
  downloads, and switch auto-download. The only way it can
  remove a file from the library is by replacing it with a download you picked for that.

In Claude's apps the answers come as posters, a list of downloads to pick from,
running downloads, a timeline and more, with buttons that do these things.

Passwords, API keys, cookies, magnet links and the like are taken out of
everything it says, also out of log lines. Settings → Claude shows what is
connected, and disconnects it. Someone who is no longer an administrator is out
at once. A backup doesn't have the connections. Sign-in is OAuth 2.1 with PKCE;
only claude.ai, claude.com and apps on your own computer can connect.

**Claude says it can't connect?** Open
`https://<your seer>/.well-known/oauth-protected-resource/mcp` in a browser.

- "seer isn't open to Claude": turn it on in Settings.
- seer's own page: this seer is older than the MCP server. Update it.
- A line with `"resource":"https://<your seer>/mcp"`: seer is ready. If it says
  `http://`, or another address, set the Public URL in Settings → General.
- If that is right, the log shows `mcp: turned away` when Claude tries. Nothing
  there means that something in front of seer stops Claude, such as Cloudflare's
  bot protection or an access list. Let
  [Anthropic's addresses](https://platform.claude.com/docs/en/api/ip-addresses)
  (`160.79.104.0/21`) through.
