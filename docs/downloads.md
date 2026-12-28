# Searching and downloading

How seer finds a release, and what you can do when it finds the wrong one or none.

## How it works

1. **Request** a movie, or a show (future episodes, everything, or the
   seasons you pick), from Discover. seer stores it
   with its TMDB/IMDb/TVDB ids and the episode list.
2. **Search**: every enabled indexer is queried in parallel (by IMDb id where
   the site supports it, otherwise by title without accents, "&" and other signs;
   a season also as "Season 1" and "Season 01"). Each release is parsed (resolution, source, codec,
   season/episode) and checked against the quality profile: resolutions in
   order of preference (default 2160p then 1080p for movies, 1080p then 720p for TV), a smallest and biggest size per hour of running time (one slider with two handles, whose ends mean no limit), a good size that follows the resolution (smaller releases score lower), minimum seeders, blocked
   and preferred words, and the languages you accept. Cams are always rejected. A title can have its own
   resolutions instead.
3. For a finished season with nothing on disk seer prefers a **season pack**,
   otherwise it downloads single episodes. Unaired episodes are skipped.
4. The best release is sent to **qBittorrent** (category `movies` or
   `series`, so qBittorrent's category save paths apply; tag `seer-<id>`), and progress is polled every 10 seconds. Torrents that error
   are blocklisted and searched again.
5. When it finishes, the video files (samples are left out, and not downloaded either) and matching `.srt`
   sidecars are **hardlinked** into the library (copied if on another
   filesystem), Jellyfin is asked to rescan just those folders, and the
   torrent and its data are removed from qBittorrent. Torrents that contain
   blocked files (exe, archives, iso…) or no video are removed and
   blocklisted as soon as their file list is known; torrents stalled for 3
   checks (5 min apart) or that fail to import 3 times are replaced.
   A season pack doesn't wait for the last episode: it downloads from the first
   episode on, and each one is in the library as soon as it is complete, with its
   subtitles. A pack is imported at the end after all when the downloads and the
   library are on different filesystems, or when it replaces files you have.
6. Every few hours (configurable) everything with auto-download on that
   is missing is searched again. In between, every 30 minutes, seer reads the newest releases
   of each indexer that has such a list (not LimeTorrents) in one or two requests and
   takes what is missing. Jellyfin is read on start and every 6 hours to mark what
   you already have. Files it has that seer didn't download are listed too, so
   you can delete or move them and add subtitles, but seer never replaces them or
   fetches subtitles for them by itself.

While nothing is found the title page says so, with how many releases there were,
why seer took none of them and when it searches again. The library shows it as
**Not found yet**.

**Pick download** on a movie, season or episode shows what the indexers have, the
best match first, with a link to its page on the site. What doesn't fit your
settings is listed below it with the reason, and you can download any of them.
Results show up as each site answers, and a line on top says which ones are
still searching. Automatic downloads wait for all of them. A proxy in front of
seer must not buffer `/api/media/*/releases` and `/api/files/*/subtitles/*`; nginx is told so by seer.

A release is recognised by the title, the original title and the other titles
TMDB has for English-speaking countries and the country it is from, such as a
Korean title in Latin letters. seer doesn't search with those other titles, but
offers them under the search field, and as buttons when nothing fits. A movie
without a year in its name isn't picked automatically.

## 1337x, RuTracker and FlareSolverr

Both are off until you turn them on under Settings → **Indexers**.

- Both are behind Cloudflare's check, which only a real browser passes.
  [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) is one, in a
  container of its own: see [`docker-compose.example.yml`](../docker-compose.example.yml), and fill in its URL
  under Settings → Indexers → FlareSolverr. Byparr has the same API and works too.
- **RuTracker** also needs a free account. When it wants a captcha, sign in there once with your
  browser from the same network, and save the settings in seer again. Its names
  are rewritten to what releases are usually called, such as
  `Breaking Bad S01 2008 BDRip 1080p MULTi RUSSIAN`. What doesn't say that it has
  the original sound counts as Russian.
- seer tries each page itself first, with the cookies FlareSolverr got the last
  time. Only when Cloudflare stops that does it ask FlareSolverr, which takes 10
  to 30 seconds. LimeTorrents goes this way too.
- The magnet link is on the page of each release on these two sites. seer reads
  it once it wants to download that release.

## Languages, better versions and disk space

- **Accepted languages** (Settings → Quality): the original language of a title,
  English and multi by default. A release that says it is dubbed in another
  language is rejected, with the reason in Pick download. Most releases name
  no language, and those are accepted.
- **Better versions** (Settings → Quality, off by default): replaces a file when
  a better release appears, until it has the quality you choose. Better means a
  higher resolution on your list, then a better source, then a proper or repack
  of the same release. The old file is only replaced once the new one is
  imported, and never by one with a lower resolution, also when a title has a
  list of its own that puts that first. It only counts for what seer downloads
  by itself while this is on: what you have already stays as it is, and so does
  what you chose with Pick download. A title can have its own setting, under
  Better versions in its menu: On also counts for the files it has already, and
  works when it is off in Settings, and Off leaves them all alone. The library's
  filter finds titles by it, and by their quality.
- **Pick download** on a title's page, a season or an episode asks what to do when there is a file already: replace it, or
  keep both. With several versions of a movie seer names them the way Jellyfin
  groups them, such as `Heat (1995) - WEBDL-1080p.mkv`, also the one that was
  there.
- **Keep free on the disk** (Settings → Library and import, 10 GB): a download
  that would go below it waits, and starts once there is space. System and the
  history say so.
- **Subtitles** that seer picked itself are replaced when a clearly better match
  appears in the first two weeks. Files you added, chose or changed, and tracks
  inside the video, are left alone.

## Downloads per series

**Downloads** puts the downloads of one series together, by season, once there
are two or more, or a season pack: open its season to see how far each episode is.
An episode that says **Ready** can be watched while the rest of the pack comes in.
Cancel an episode, a season or the whole series there. seer then
either leaves those episodes alone (their auto-download goes off, the rest of the
series stays as it is) or blocks these releases and looks for others. A season
pack is one download, so its episodes can only be cancelled together.

Under the downloads, **History** has everything that happened, a row per title for
each day. Open a title and then a step to see the release, its files in the library
and the technical details. When a download failed and seer can't replace it, the
title is on top under **Needs attention**, until something else comes in or you
dismiss it.

## Blocked releases

Downloads → **Blocked downloads** lists what failed or was turned down, by title and
with the reason. seer skips these until you unblock them, one at a time or all of
a title.

## Moving a wrong download

A download that turns out to be another movie, series or episode can be moved to
where it belongs: **Manage files** → **Move…** for files in the library, or the ⋯
menu of a download in **Downloads** while it still runs. A title that isn't in the
library yet is added, with auto-download off.

- For a series you pick the episode. seer matches the files of a season pack by the
  numbers in their names, and you can correct each one or leave it out.
- When the title or episode has a file already, you choose to replace it or to
  keep both.
- Subtitles that came with the file or that you added move along. Those seer found
  for the wrong title are deleted, and it looks for new ones.
- The release is blocked for the title it came from only. **Search again** looks for
  another one right away; switched off, auto-download goes off for it.
- Torrents in qBittorrent stay as they are.

## Deleting files

**Manage files** on a movie or series page deletes files from disk: a movie, a
whole series, seasons or single episodes. seer shows the files with their sizes
and asks before it deletes anything, because it can't be undone.

- Subtitles named after a video go with it, and folders without videos are
  cleaned up.
- Auto-download is turned off for deleted episodes and movies, so they are not
  downloaded again.
- A torrent that is still in qBittorrent holds the same data, so it is removed
  too, unless it also holds files you keep.
- The title itself stays in the library. With everything selected, you can tick a box
  to remove it as well.
- Deleted files can't be played any more right away, also while Jellyfin still
  lists them.

The ⓘ button of a file shows what is in it: the video codec, picture size, HDR,
bit rate, and every sound and subtitle track. seer reads this from Jellyfin, so a
new file has it once Jellyfin has scanned it.

**Remove from library** only takes a title out of seer's library, and leaves its
files alone. Downloads of it that still run are cancelled. Jellyfin still has the
files, but seer leaves the title out until you add or request it again. Then its
files are back at once, and it isn't downloaded again.

## Clean up

**Clean up** lists titles that everyone who started them has watched, at least 30
days ago, and titles that nobody watched in a year, with their size. It goes by
what Jellyfin knows of each person. It only suggests: **Manage files** is where
you delete, and **Keep** takes a title off the list.
