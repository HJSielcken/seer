# Subtitles

seer takes the subtitles in the video first, then looks at OpenSubtitles, SubVault for series and YIFY Subtitles for movies.

## Managing subtitles

Under a title's Files, each file shows which of your languages it has subtitles
in. The **Subtitles** button lists all of them, in any language: the tracks inside
the video and every `.srt` that belongs to it, whether named after the video
(`<video>.en.srt`, `<video>.2_English.srt`, `<video>.srt`) or left in a `Subs`
folder. Languages that aren't in Settings are folded away. There you can open one, take out the hearing-impaired tags, delete a
separate file, or add your own `.srt`.

- A language can have several files. The first is `<video>.en.srt`; the next
  says where it is from, like `<video>.Cleaned.en.srt`,
  `<video>.SubVault.en.srt` or `<video>.Added.en.srt`, and Jellyfin shows that
  word.
- Once the last subtitle in one of your languages is deleted, seer looks for
  another within a day. **Delete and block** keeps it from downloading the
  same one again, for any file and from any site. **Manage** lists what is
  blocked for a movie or episode, to unblock it; choosing it yourself
  under Search does that too.
- When a download is imported, English and your languages come along from its
  `Subs` folder, for season packs too.

## Finding subtitles by hand

**Search** in that dialog searches in any language, not only the
ones in Settings, and adds the one you choose next to the video. A file that
is already there is never replaced. It works like Pick download: the best match
is on top, and results show up as each site answers. What may be for another
movie or episode, is machine translated or is blocked stands apart.

The magnifier searches with your own words. Only OpenSubtitles really searches
with them; YIFY Subtitles and SubVault have a list per movie or episode, and the
words leave out what doesn't have them. A subtitle with only the lines in another
language says **Forced**, and seer never picks one by itself.

The subtitle panel of the player and the remote has **Download**, which opens the same
search for the file that is playing.

## Hearing-impaired subtitles

A subtitle for the hearing-impaired says **HI** under Manage. seer
looks at the text for this, so it also works for tracks that aren't marked.
Opening it shows the sounds, names of speakers and song lyrics in it
struck out, with what is left. **Remove HI tags** puts that in place of the
file, or in a file next to the video for a track inside it;
**Restore original** goes back. Untick a line to keep it as it is.
Both are in the subtitle panel of the player and the remote too, for the subtitle that is on.

- Round brackets in the middle of a sentence stay, as in "He's not even (an
  ethnic) Sherpa." Those at the start or end of a line or between sentences are
  taken out, and so is everything in square brackets.
- For a track inside the video, the video itself is not changed. Players such as
  Jellyfin prefer the file next to it.
- Pictures (PGS, VobSub) and styled subtitles (ASS) can't be cleaned.
- New downloads are cleaned by themselves while **No hearing-impaired (HI)
  tags** is on: those that their site marks as hearing-impaired, and those with
  tags in at least 1 in 50 lines. Their original is kept too. Other subtitles,
  such as those that came with the video, stay as they are.

## Editing subtitles

[Claude](claude.md) can change the text of subtitles, such as names without
capitals, or write a complete file, also with other times. Such a subtitle says **Edited** under Manage; opening it shows the
lines that changed, and **Restore original** goes back to how it was before
editing, and before HI tags were removed.

- A video that plays shows the new text without stopping: a TV right away, also seer's app
  on an LG TV, and a browser or phone within ten seconds. A TV with Google's player loads
  the video again at the same place, when the subtitle that is on changed.
- A video can have several subtitles in a language. Claude can change them all at once, for
  a whole season too, and put them all back. Those made of pictures, or with styled text,
  can't be changed.
- seer doesn't replace an edited subtitle by a better one it finds. When the
  video gets a better version, the edited subtitle goes along with it, without
  its original.
- For a track inside the video, the edited one goes next to the video.
- Pictures and styled subtitles can't be edited.
- Remove HI tags before editing; afterwards that takes restoring the original.

`go run ./dev/subscan /data/Movies /data/Series` tries the rules on a whole
library without changing anything.
