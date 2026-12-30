// What the player and the remote of a TV can do about the subtitles of the file
// that plays: download another, and take out what is for the hearing-impaired. For a
// torrent that comes in it works alike, but what you change is gone with the stream.
import { useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { strings } from './strings.js';
import { StreamSubtitles, Subtitles, SubtitleView } from './subtitle.jsx';

// useSubtitleTools gives the buttons, and the dialog that one of them opened.
// changed({ key, same }) has the screen look again which subtitles there are:
// key is the one to show, same says that it is the one that was on (play.Changed).
export function useSubtitleTools({ p, track, changed, onOpen, onClose }) {
  const [open, setOpen] = useState(null);
  const [busy, setBusy] = useState(false);
  const touched = useRef(false); // something changed under Manage
  if (p?.stream ? !can('stream') : !p?.file || !can('manage_library')) return {};
  const item = track && { key: track.key, lang: track.lang };
  const show = async (what) => {
    setBusy(true);
    try {
      if (p.stream) {
        const s = await api.get(`/streams/${p.stream}`);
        setOpen({ what, f: { stream: p.stream, path: s.file, episode: p.episode || null }, item, wanted: s.subtitleLanguages, canFind: s.canFindSubtitles });
        onOpen?.();
        setBusy(false);
        return;
      }
      const m = await api.get(`/media/${p.mediaId}`);
      const f = m.files.find((x) => x.id === p.file);
      if (!f) throw new Error(strings.play.fileGone);
      touched.current = false;
      setOpen({ what, f, wanted: m.subtitleLanguages, canFind: m.canFindSubtitles, item });
      onOpen?.();
    } catch (e) { toast(e.message, true); }
    setBusy(false);
  };
  const close = () => {
    if (touched.current) changed({});
    setOpen(null);
    onClose?.();
  };
  const buttons = (
    <div class="sub-tools">
      <button type="button" disabled={busy} onClick={() => show('find')}><Icon name="activity" size={16} />{strings.releases.download}</button>
      {track?.tags && <button type="button" disabled={busy} onClick={() => show('tags')}>{track.tags === 'out' ? strings.subtitles.restore : strings.subtitles.removeTags}</button>}
    </div>
  );
  // With hearing-impaired tags, show them right away.
  const added = (item, v) => {
    touched.current = false;
    changed({ key: item.key });
    if (v?.hi && !v.cleaned) setOpen({ ...open, what: 'tags', item }); else close();
  };
  let dialog = null;
  if (open?.what === 'tags') {
    dialog = <SubtitleView f={open.f} item={open.item} onClose={close} onChanged={(key) => changed({ key, same: true })} />;
  } else if (open?.f.stream) {
    dialog = <StreamSubtitles f={open.f} wanted={open.wanted} canFind={open.canFind} onClose={close} onAdded={added} />;
  } else if (open) {
    const { f, wanted } = open;
    dialog = (
      <Subtitles f={f} find={wanted.find((l) => !f.subtitles?.[l] || f.subtitles[l] === 'missing') || wanted[0] || 'en'} wanted={wanted} canFind={open.canFind}
        onClose={close} reload={() => { touched.current = true; }}
        onAdded={added} />
    );
  }
  return { buttons, dialog };
}
