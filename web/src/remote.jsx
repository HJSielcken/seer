// What is on a TV: a bar at the bottom of every page, and the whole remote
// behind it.
import { useEffect, useRef, useState } from 'preact/hooks';
import { can, img } from './api.js';
import { serve } from './chromecast.js';
import { useCommands } from './commands.js';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Choice } from './choice.jsx';
import { choosePlayer, onRemote, steers, usePlayer, watchHref } from './play-on.jsx';
import { Details, Slider, Subtitles } from './player-parts.jsx';
import { fill, strings } from './strings.js';
import { useSubtitleTools } from './subtitle-tools.jsx';
import { clock, control, qualityNames, remember, skipAt, skipLabel, trackName, useNow, useTVs } from './playing.js';

const w = strings.play;
const states = { loading: w.starting, buffering: w.loading, playing: w.on, paused: w.paused };
const stateText = (c) => c.error || fill(c.allow ? w.allow : states[c.state], { tv: c.device.name });

function useRemote(cast, reload) {
  const now = useNow(cast);
  const tv = cast.device.id;
  const press = async (action, body) => { try { await control(tv, action, body); reload(); } catch (e) { toast(e.message, true); } };
  const ready = cast.state !== 'loading' && !cast.error && !!cast.play;
  return {
    now, press, ready, paused: cast.state === 'paused',
    toggle: () => press(cast.state === 'paused' ? 'play' : 'pause'),
    seek: (position) => press('seek', { position: Math.max(0, position) }),
    here: async () => {
      const p = cast.play;
      await press('stop');
      choosePlayer(null);
      location.hash = watchHref(p.mediaId, p, Math.floor(now));
    },
  };
}

export function CastBars() {
  const { casts: all, devices, reload } = useTVs();
  const [open, setOpen] = useState(''); // the TV whose remote is open
  usePlayer();
  useEffect(() => { serve(); }, []); // what this browser casts goes on after a reload
  useEffect(() => { onRemote(setOpen); return () => onRemote(() => {}); }, []);
  // What somebody watches on the TV itself is only there for who connects with it.
  const casts = all.filter((c) => !c.byTV || steers(c, devices));
  if (!casts.length) return null;
  return <div class="castbars">{casts.map((c) => <CastBar key={c.device.id} cast={c} reload={reload} open={open === c.device.id} setOpen={(on) => setOpen(on ? c.device.id : '')} />)}</div>;
}

function CastBar({ cast, reload, open, setOpen }) {
  const r = useRemote(cast, reload);
  const p = cast.play;
  useCommands([
    r.ready && { group: 'On the TV', label: r.paused ? 'Resume on the TV' : 'Pause the TV', icon: r.paused ? 'play' : 'pause', run: r.toggle },
    { group: 'On the TV', label: `Stop ${cast.device.name}`, icon: 'stop', words: 'cast tv', run: () => r.press('stop') },
  ]);
  return (
    <>
      <div class={`castbar ${cast.error ? 'bad' : ''}`} role="region" aria-label={`On ${cast.device.name}`}>
        <i class="castbar-line" style={{ width: `${p?.duration ? (r.now / p.duration) * 100 : 0}%` }} aria-hidden="true" />
        <button type="button" class="castbar-what plain" onClick={() => setOpen(true)} aria-label={`Remote of ${cast.device.name}`}>
          {p?.poster ? <img src={img(p.poster, 'w92')} alt="" /> : <Icon name="cast" size={24} />}
          <span class="grow">
            <strong>{p ? [p.title, p.line].filter(Boolean).join(' ') : cast.device.name}</strong>
            <span class="small">{stateText(cast)}</span>
          </span>
        </button>
        {r.ready && (
          <>
            <button type="button" class="icon plain wide-only" aria-label="Back 10 seconds" title="Back 10 seconds" onClick={() => r.seek(r.now - 10)}><Icon name="back10" size={24} /></button>
            <button type="button" class="icon plain" aria-label={r.paused ? 'Play' : 'Pause'} title={r.paused ? 'Play' : 'Pause'} onClick={r.toggle}><Icon name={r.paused ? 'play' : 'pause'} size={24} /></button>
            <button type="button" class="icon plain wide-only" aria-label={strings.play.on30} title={strings.play.on30} onClick={() => r.seek(r.now + 30)}><Icon name="on30" size={24} /></button>
            <span class="small wide-only">{clock(r.now)} of {clock(p.duration)}</span>
          </>
        )}
        <button type="button" class="icon plain" aria-label="Stop" title="Stop" onClick={() => r.press('stop')}><Icon name={cast.error ? 'x' : 'stop'} size={22} /></button>
      </div>
      {open && <Remote cast={cast} r={r} onClose={() => setOpen(false)} />}
    </>
  );
}

function Remote({ cast, r, onClose }) {
  const p = cast.play;
  const [style, setStyle] = useState(p?.style);
  const [volume, setVolume] = useState(null);
  const [delay, setDelay] = useState(null); // until the TV has it
  const [tab, setTab] = useState('choose'); // of the subtitles
  const sending = useRef(), delaying = useRef();
  // Pressing a button a few times is one change for the TV.
  const later = (fn) => { clearTimeout(sending.current); sending.current = setTimeout(fn, 300); };
  useEffect(() => { if (p?.style) setStyle(p.style); }, [p?.id]);
  const restyle = (next) => { setStyle(next); later(() => r.press('style', { style: next })); };
  const track = p?.subtitles.find((t) => t.index === p.subtitle);
  useEffect(() => setDelay(null), [p?.id, p?.subtitle]);
  const redelay = (next) => {
    setDelay(next);
    clearTimeout(delaying.current);
    delaying.current = setTimeout(() => r.press('delay', { subtitle: p.subtitle, delay: next }), 300);
  };
  const tools = useSubtitleTools({ p, track, changed: (what) => r.press('subtitles', what) });
  const loud = volume ?? cast.volume;
  const skip = skipAt(p, r.now);
  return (
    <>
    <Modal title={cast.device.name} about={p ? [p.title, p.line].filter(Boolean).join(' ') : ''} class="ask remote" onClose={onClose}>
      {cast.error && <p class="error">{cast.error}</p>}
      {!r.ready && !cast.error && <p class="muted">{cast.allow ? fill(w.allowHint, { tv: cast.device.name }) : w.startingNow}</p>}
      {r.ready && (
        <>
          <Slider value={r.now} max={p.duration} onChange={r.seek} />
          <div class="remote-buttons">
            <button type="button" class="icon plain" aria-label="Back 10 seconds" title="Back 10 seconds" onClick={() => r.seek(r.now - 10)}><Icon name="back10" size={28} /></button>
            <button type="button" class="icon primary" aria-label={r.paused ? 'Play' : 'Pause'} title={r.paused ? 'Play' : 'Pause'} onClick={r.toggle}><Icon name={r.paused ? 'play' : 'pause'} size={30} /></button>
            <button type="button" class="icon plain" aria-label={strings.play.on30} title={strings.play.on30} onClick={() => r.seek(r.now + 30)}><Icon name="on30" size={28} /></button>
            {p.next && <button type="button" class="icon plain" aria-label={`Next: ${p.next.title}`} title={`Next: ${p.next.title}`} onClick={() => r.press('next')}><Icon name="skip" size={26} /></button>}
          </div>
          {skip && <button type="button" class="remote-skip" onClick={() => (skip.last ? r.press('next') : r.seek(skip.end))}><Icon name="skip" size={16} />{skip.last ? strings.play.nextEpisode : skipLabel(skip)}</button>}
          {cast.counting && <button type="button" class="remote-skip" onClick={() => r.press('stay')}>{strings.play.notNow}</button>}
          {!cast.fixedVolume && (
            <div class="timeline">
              <button type="button" class="icon plain" aria-label={cast.muted ? 'Sound on' : 'Sound off'} title={cast.muted ? 'Sound on' : 'Sound off'} onClick={() => r.press('mute', { muted: !cast.muted })}><Icon name={cast.muted ? 'mute' : 'volume'} size={22} /></button>
              <input type="range" min={0} max={1} step={0.02} aria-label="Volume of the TV" value={loud} style={{ '--at': `${loud * 100}%` }}
                onInput={(e) => { const v = Number(e.currentTarget.value); setVolume(v); later(() => r.press('volume', { volume: v }).then(() => setVolume(null))); }} />
              <span>{Math.round(loud * 100)}%</span>
            </div>
          )}
          <div class="remote-more">
            {can('watch') && <button type="button" onClick={r.here}><Icon name="screen" size={16} />Play here</button>}
            <button type="button" onClick={() => { onClose(); r.press('stop'); }}><Icon name="stop" size={16} />Stop</button>
          </div>
          {(p.subtitles.length > 0 || tools.buttons) && <>
            <h3>Subtitles</h3>
            <Subtitles p={p} value={p.subtitle} tab={tab} onTab={setTab} tools={tools.buttons} style={style || p.style} delay={delay ?? track?.delay ?? 0} onChange={restyle} onDelay={redelay}
              onPick={(subtitle) => { remember('subtitles', p.subtitles.find((t) => t.index === subtitle)?.lang || ''); r.press('tracks', { subtitle }); }} />
          </>}
          {p.audioTracks.length > 1 && <><h3>Sound</h3><Choice label="Sound" options={p.audioTracks.map((t) => [t.index, trackName(t)])} value={p.audio} onPick={(audio) => r.press('tracks', { audio })} /></>}
          <h3>Quality</h3>
          <Choice label="Quality" options={p.qualities.map((q) => [q, qualityNames[q]])} value={p.quality} onPick={(quality) => r.press('tracks', { quality })} />
          <h3>Playback details</h3>
          <Details p={p} more={[['Started by', cast.user]]} />
        </>
      )}
    </Modal>
    {tools.dialog}
    </>
  );
}
