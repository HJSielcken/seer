// What is on a TV, or on another phone or browser of this person: a bar at the bottom of every page, and the whole remote
// behind it.
import { useEffect, useRef, useState } from 'preact/hooks';
import { can, img } from './api.js';
import { serve } from './chromecast.js';
import { useCommands } from './commands.js';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Choice } from './choice.jsx';
import { Devices, useMoving } from './devices.jsx';
import { Disconnect, onRemote, player, steers, usePlayer } from './play-on.jsx';
import { Details, Slider, Subtitles } from './player-parts.jsx';
import { clock as timeOfDay } from './format.js';
import { fill, strings } from './strings.js';
import { useTorrent } from './streams.jsx';
import { useSubtitleTools } from './subtitle-tools.jsx';
import { clock, control, qualityOptions, remember, skipAt, skipLabel, titlePage, trackName, useNow, useTVs } from './playing.js';

const w = strings.play;
const states = { loading: w.starting, buffering: w.loading, playing: w.on, paused: w.paused };
const stateText = (c) => c.error || fill(c.allow ? w.allow : states[c.state], { tv: c.device.name });

function useRemote(cast, reload) {
  const now = useNow(cast);
  const tv = cast.device.id;
  const press = async (action, body) => { try { await control(tv, action, body); reload(); } catch (e) { toast(e.message, true); } };
  const ready = cast.state !== 'loading' && !cast.error && !!cast.play;
  return {
    now, press, ready, reload, paused: cast.state === 'paused',
    toggle: () => press(cast.state === 'paused' ? 'play' : 'pause'),
    seek: (position) => press('seek', { position: Math.max(0, position) }),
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
    r.ready && { group: 'Playing', label: `${r.paused ? 'Resume on' : 'Pause'} ${cast.device.name}`, icon: r.paused ? 'play' : 'pause', run: r.toggle },
    { group: 'Playing', label: `Stop ${cast.device.name}`, icon: 'stop', words: 'cast tv', run: () => r.press('stop') },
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

// The remote is play and volume. The rest is behind the row under them, on a
// screen of its own.
function Remote({ cast, r, onClose }) {
  const p = cast.play;
  const [screen, setScreen] = useState(''); // subtitles, quality, devices or details
  const goesTo = useMoving(cast.device.id);
  const [style, setStyle] = useState(p?.style);
  const [volume, setVolume] = useState(null); // until the TV has it
  const [delay, setDelay] = useState(null); // the same
  const [tab, setTab] = useState('choose'); // of the subtitles
  const styling = useRef(), delaying = useRef(), sounding = useRef(), body = useRef(), from = useRef('');
  // Pressing a button a few times is one change for the TV.
  const later = (timer, fn) => { clearTimeout(timer.current); timer.current = setTimeout(fn, 300); };
  useEffect(() => { if (p?.style) setStyle(p.style); }, [p?.id]);
  const restyle = (next) => { setStyle(next); later(styling, () => r.press('style', { style: next })); };
  const track = p?.subtitles.find((t) => t.index === p.subtitle);
  useEffect(() => setDelay(null), [p?.id, p?.subtitle]);
  const redelay = (next) => { setDelay(next); later(delaying, () => r.press('delay', { subtitle: p.subtitle, delay: next })); };
  const tools = useSubtitleTools({ p, track, changed: (what) => r.press('subtitles', what) });
  const torrent = useTorrent({ p, on: cast.device.id, change: async (id) => { await control(cast.device.id, 'torrent', { stream: id }); setScreen(''); r.reload(); } });
  const fixed = !!cast.fixedVolume; // then it is still there, with why it does nothing
  const loud = fixed ? cast.volume : volume ?? cast.volume;
  const sound = (to) => {
    const next = Math.min(1, Math.max(0, Math.round(to * 100) / 100));
    setVolume(next);
    later(sounding, async () => {
      const mine = sounding.current;
      await r.press('volume', { volume: next });
      // The next answer of the server has it.
      if (sounding.current === mine) sounding.current = setTimeout(() => setVolume(null), 1500);
    });
  };
  const back = () => setScreen('');
  // The button that had the focus is gone, so it goes to the one that leads back.
  useEffect(() => {
    if (!screen && !from.current) return;
    const dialog = body.current?.closest('dialog');
    dialog?.scrollTo(0, 0);
    dialog?.querySelector(screen ? '.picker-head button' : `[data-screen=${from.current}]`)?.focus();
    from.current = screen;
  }, [screen]);

  const skip = skipAt(p, r.now);
  const both = p?.audioTracks.length > 1; // sound beside the quality
  const sizes = !p?.stream || p.qualities.length > 1; // a stream may only have what it is
  const names = { subtitles: w.subtitles, quality: p?.stream ? strings.stream.options : both ? w.options : w.quality, devices: w.devices, details: w.details };
  const at = r.ready ? screen : '';
  const button = (label, icon, size, onClick, cls = 'plain', disabled = false) => <button type="button" disabled={disabled} class={`icon ${cls}`} aria-label={label} title={label} onClick={onClick}><Icon name={icon} size={size} /></button>;
  const more = (key, icon, label) => <button type="button" class="plain" data-screen={key} onClick={() => setScreen(key)}><Icon name={icon} size={22} />{label}</button>;
  const page = p && titlePage(p);
  const ends = r.ready && !cast.counting && fill(w.endsAt, { time: timeOfDay(new Date(Date.now() + (p.duration - r.now) * 1000)) });
  const on = goesTo ? `${cast.device.name}. ${fill(w.startsThere, { device: goesTo })}…` : [cast.device.name, ends].filter(Boolean).join(' · ');
  const head = at ? { title: names[at], onBack: back } : {
    title: page ? <a href={page} title={fill(w.goTo, { title: p.title })} onClick={onClose}>{p.title}<Icon name="right" size={20} /></a> : p?.title || cast.device.name, label: fill(w.remoteOf, { tv: cast.device.name }),
    about: p && <>{p.line && <span class="block">{p.line}</span>}<span class="remote-tv"><Icon name="casting" size={16} />{on}</span></>,
  };
  return (
    <>
    <Modal {...head} class="ask remote" onClose={onClose}>
      <div ref={body}>
      {cast.error && <p class="error">{cast.error}</p>}
      {!r.ready && !cast.error && <p class="muted">{cast.allow ? fill(w.allowHint, { tv: cast.device.name }) : w.startingNow}</p>}
      {r.ready && !at && (
        <>
          {(p.skips?.length > 0 || cast.counting) && <div class="remote-line">
            {cast.counting && <button type="button" onClick={() => r.press('stay')}>{w.notNow}</button>}
            {skip && <button type="button" class="solid" onClick={() => (skip.last ? r.press('next') : r.seek(skip.end))}><Icon name="skip" size={16} />{skip.last ? w.nextEpisode : skipLabel(skip)}</button>}
          </div>}
          <Slider value={r.now} max={p.duration} onChange={r.seek} />
          <div class="remote-buttons">
            {button(w.stop, 'stop', 32, () => { onClose(); r.press('stop'); })}
            {button(w.back10, 'back10', 34, () => r.seek(r.now - 10))}
            {button(r.paused ? w.play : w.pause, r.paused ? 'play' : 'pause', 40, r.toggle, 'primary')}
            {button(w.on30, 'on30', 34, () => r.seek(r.now + 30))}
            {/* Also without a next one, so Stop has something opposite it and the row is even. */}
            {button(p.next ? fill(w.next, { title: p.next.title }) : w.noNext, 'skip', 32, () => r.press('next'), 'plain', !p.next)}
          </div>
          <div class="remote-volume">
            <div>
              <button type="button" class="plain" disabled={fixed} aria-label={cast.muted ? w.soundOn : w.soundOff} title={cast.muted ? w.soundOn : w.soundOff} onClick={() => r.press('mute', { muted: !cast.muted })}><Icon name={cast.muted ? 'mute' : 'volume'} size={20} />{w.volume}</button>
              {!fixed && <span>{Math.round(loud * 100)}%</span>}
            </div>
            <div class="timeline">
              {button(w.quieter, 'minus', 26, () => sound(loud - 0.02), 'plain', fixed)}
              <input type="range" disabled={fixed} min={0} max={1} step={0.01} aria-label={w.volume} value={loud} style={{ '--at': `${loud * 100}%` }} onInput={(e) => sound(Number(e.currentTarget.value))} />
              {button(w.louder, 'plus', 26, () => sound(loud + 0.02), 'plain', fixed)}
            </div>
            {fixed && <p class="small muted">{w.volumeFixed}</p>}
          </div>
          <div class="remote-more">
            {(p.subtitles.length > 0 || tools.buttons) && more('subtitles', 'subtitle', w.subtitles)}
            {more('quality', 'tune', p.stream ? strings.stream.torrent : w.quality)}
            {more('devices', 'devices', w.devices)}
            {more('details', 'info', strings.common.details)}
          </div>
        </>
      )}
      {at === 'subtitles' && (
        <Subtitles p={p} value={p.subtitle} tab={tab} onTab={setTab} tools={tools.buttons} style={style || p.style} delay={delay ?? track?.delay ?? 0} onChange={restyle} onDelay={redelay}
          onPick={(subtitle) => { remember('subtitles', p.subtitles.find((t) => t.index === subtitle)?.lang || ''); r.press('tracks', { subtitle }); }} />
      )}
      {at === 'quality' && (
        <>
          {torrent.line}
          {both && <><h3>{w.sound}</h3><Choice label={w.sound} options={p.audioTracks.map((t) => [t.index, trackName(t)])} value={p.audio} onPick={(audio) => r.press('tracks', { audio })} /></>}
          {sizes && (both || p.stream) && <h3>{w.quality}</h3>}
          {sizes && <Choice label={w.quality} options={qualityOptions(p)} value={p.quality} onPick={(quality) => r.press('tracks', { quality })} />}
        </>
      )}
      {at === 'devices' && (
        <>
          <Devices from={{ device: cast.device.id }} onPick={back} />
          {player()?.name === cast.device.name && <Disconnect onDone={onClose} />}
        </>
      )}
      {at === 'details' && <Details p={p} more={[[w.startedBy, cast.user]]} />}
      </div>
    </Modal>
    {tools.dialog}{torrent.dialog}
    </>
  );
}
