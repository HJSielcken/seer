// Stream: plays a release right away, with this browser as the torrent client.
// An experiment, on under Settings → General.
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { Error as Problem } from './components.jsx';
import { Modal } from './dialog.jsx';
import { epCode, languageName, plural } from './format.js';

const isVideo = /\.(mkv|mp4|m4v|webm|mov|ts|avi)$/i;
const base = (name) => name.split('/').pop();

// pick is the file that was asked for: the episode, else the largest video.
function pick(files, season, episode) {
  const videos = files.filter((f) => isVideo.test(f.name)).sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
  const code = episode && new RegExp(`(s0*${season}[ ._-]*e0*${episode}|\\b${season}x0*${episode})(?!\\d)`, 'i');
  const largest = [...videos].sort((a, b) => b.size - a.size)[0];
  return { videos, file: (code && videos.find((f) => code.test(base(f.name)))) || largest };
}

export function Stream({ release, title, season, episode, onClose }) {
  const video = useRef();
  const torrent = useRef();
  const player = useRef();
  const [files, setFiles] = useState([]);
  const [file, setFile] = useState(null);
  const [sound, setSound] = useState(null); // {all, now, silent}
  const [state, setState] = useState({ step: 'Starting…' });
  const [err, setErr] = useState(null);

  useEffect(() => {
    let gone = false;
    api.post('/stream', { release }).then(async (s) => {
      const { Torrent } = await import('./torrent.js');
      if (gone) return;
      torrent.current = new Torrent(s, {
        onReady: (all) => {
          const { videos, file: first } = pick(all, season, episode);
          if (!first) { setErr(new Error('There is no video in this torrent.')); torrent.current.close(); return; }
          setFiles(videos);
          setFile(first);
        },
        onEnd: setErr,
      });
    }).catch((e) => { if (!gone) setErr(e); });
    const timer = setInterval(() => {
      const t = torrent.current, v = video.current, p = player.current;
      if (!t || !v) return;
      const ahead = p ? Math.max(0, p.buffered(v.currentTime) - v.currentTime) : 0;
      setState({
        step: ahead || v.readyState > 2 ? '' : t.info ? 'Loading the video…' : t.connected ? 'Getting the list of files…' : 'Looking for peers…',
        peers: t.connected, speed: t.speed, ahead,
      });
    }, 500);
    return () => { gone = true; clearInterval(timer); torrent.current?.close(); };
  }, []);

  useEffect(() => {
    if (!file) return;
    let p, gone = false;
    setSound(null);
    import('./torrent-player.js').then(({ Player }) => {
      if (gone) return;
      const t = torrent.current;
      p = player.current = new Player(video.current, { size: file.size, read: (a, b) => t.read(file, a, b) }, { onSeek: () => t.forget(), onError: setErr });
      return p.open().then(() => {
        if (gone) return;
        setSound({ all: p.sounds, now: p.sounds.indexOf(p.sound), silent: p.silent });
        video.current.play().catch(() => {}); // else the play button is there
      });
    }).catch((e) => { if (!gone && e?.name !== 'AbortError') setErr(e); });
    return () => { gone = true; p?.close(); player.current = null; torrent.current?.forget(); };
  }, [file]);

  // The screen stays on while it plays, which the browser does by itself.
  const label = episode ? `, ${epCode(season, episode)}` : season ? `, season ${season}` : '';
  return (
    <Modal title="Stream" about={`${title}${label}`} class="picker stream" onClose={onClose}>
      <div class="picker-list">
        <Problem error={err} />
        <video ref={video} controls playsinline hidden={!!err} />
        {!err && <p class="muted small" role="status">{[state.step, state.peers > 0 && plural(state.peers, 'peer'), state.speed > 1024 && `${bytes(state.speed)} per second`, state.ahead > 0 && `${plural(Math.round(state.ahead), 'second')} ready`].filter(Boolean).join(' · ')}</p>}
        {sound?.silent && <p class="bad small">This browser can't play the sound of this release (DTS or TrueHD).</p>}
        {files.length > 1 && (
          <label class="field"><span class="field-label">File</span>
            <select value={files.indexOf(file)} onChange={(e) => { setErr(null); setFile(files[e.currentTarget.value]); }}>
              {files.map((f, i) => <option key={f.name} value={i}>{base(f.name)}</option>)}
            </select></label>
        )}
        {sound?.all.length > 1 && (
          <label class="field"><span class="field-label">Sound</span>
            <select value={sound.now} onChange={(e) => { const now = Number(e.currentTarget.value); setSound({ ...sound, now }); player.current.setSound(sound.all[now]); }}>
              {sound.all.map((s, i) => <option key={i} value={i} disabled={!s.codec}>{[languageName(s.language) || s.language, s.name].filter(Boolean).join(' · ')}</option>)}
            </select></label>
        )}
      </div>
    </Modal>
  );
}
