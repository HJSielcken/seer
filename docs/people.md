# Requests, problems and notifications

For everyone who uses seer.

## Signing in

With your Jellyfin username and password, or without typing a password:

- **QR code** on the sign-in page: scan it with the Android app where you are
  signed in, under My settings, Sign in a browser. The app asks before it does.
- **Connect your phone** under My settings: a QR code that signs the app in.
- **Jellyfin code**: enter the code seer shows in a Jellyfin app, under your
  profile, Quick Connect. It is there when Quick Connect is on in Jellyfin.

Each code works once, for five minutes.

## Problems, requests and collections

- **Report a problem** on a title's page tells the people who manage the library
  about wrong audio, bad subtitles or a broken video, for one episode or the
  whole title. They answer or solve it under **Problems**. The person who
  reported it sees the answer there, and gets a message if they left that ticked.
- **Declining a request** can come with a reason. The person who asked sees it
  under Requests and in the message about it.
- A movie shows the **collection** it belongs to, with what you have. **Request
  missing** asks for the rest, under the usual limits and approval. People who
  manage the library can **follow** a collection: films that aren't out yet, and
  new ones as they are announced, are then added by themselves (checked every 12
  hours).

## Actors and directors

Pick somebody from the **Cast** on a title's page, or the name of its director, for a
page about them: who they are, and the movies and series they **acted in** or
**directed**, the newest first, with what of it is in the library. Talk shows and news
are left out, and so is what you hid.

## Favorites

**Add to favorites**, in the menu of a title in the library or on its page, puts a
movie or series on your **Favorites** page: under **More** on a phone, and in the
menu on the left on a computer and an LG TV. In the library that menu opens with
a long press or a right click. They are the favorites of your Jellyfin account,
so Jellyfin's own apps show the same ones. The title has to be in Jellyfin, and
you have to sign in with your Jellyfin account.

## Hiding titles

**Hide for me**, in the menu of a title in the library or on its page, keeps a
movie or series out of your library, search, Home, the calendar and the
suggestions. It is only for you: others still see it, and nothing happens to its
files or downloads. Pages about managing, such as Downloads and Requests, still
show it. **My settings → Hidden titles** lists what you hid, to show it again.

## seer as an app, with notifications

Install seer from the browser's menu (on an iPhone or iPad: Share → Add to Home
Screen). Each person can then turn on notifications for that device on their
profile page; it gets the same events they chose there for messages.

- Browsers only allow this over https, and on an iPhone or iPad only for the
  installed app.
- seer sends them through the push service of the browser's maker, encrypted so
  that only the device can read them. It needs to reach the internet for that,
  on port 443.
- The key for this is made on the first start and kept as `vapid.pem` next to the
  database. Without that file every device has to turn notifications on again.

## When something breaks

seer can send a message when an indexer, qBittorrent or Jellyfin has not worked
for a while or the disk is nearly full, and another when it works again. People
who manage settings turn on **Service problems** for their emails under their own
account; for a webhook, tick it under Settings → Webhooks. A webhook without any
event ticked gets everything, so this too.

## Search, commands and theme

- **Ctrl+K** searches your library and TMDB, **F1** or **Ctrl+Shift+K** opens the
  commands (pages, actions, settings and whatever the open page can do). Use
  Cmd on a Mac. Typing `>` in search also switches to commands.
- Search lists what you have first, then everything else on TMDB.
- Before you type, search recommends titles you don't have yet, based on your
  latest requests and the newest titles in the library.
- Light and dark theme, following the device unless you pick one. With the
  Dark Reader extension on, seer shows its own dark theme and asks Dark Reader
  to leave the page alone. When you pick the light theme, it stays light.
