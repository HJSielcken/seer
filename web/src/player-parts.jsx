// What the player of the web app, seer's own player on a TV you cast to (web/tv)
// and the remote have in common, so they look and work the same.
import { useEffect, useRef, useState } from 'preact/hooks';
import { Choice } from './choice.jsx';
import { Icon } from './icons.jsx';
import { Seg } from './components.jsx';
import { cleanDelay, clock, delayText, howSent, spoken, stepDelay, trackName, usualStyle } from './playing.js';
import { chosen, lookOptions, other, usualLook } from './subtitle-look.js';
import { bitRate } from './format.js';
import { fill as fillIn, strings } from './strings.js';
import { onTV } from './webos.js';

// Stepper makes something less or more. With a remote it is one thing to go to,
// where left and right change it.
export function Stepper({ label, value, less, more, onLess, onMore, icons = ['minus', 'plus'] }) {
  const slides = onTV && {
    role: 'slider', tabIndex: 0, 'aria-label': label, 'aria-valuetext': value,
    onKeyDown: (e) => {
      const does = { ArrowLeft: onLess, ArrowRight: onMore }[e.key];
      if (does) { e.preventDefault(); does(); }
    },
  };
  const button = (name, icon, does) => <button type="button" class="icon" tabIndex={onTV ? -1 : undefined} aria-label={name} title={name} onClick={does}><Icon name={icon} /></button>;
  return (
    <div class="stepper" {...slides}>
      <span class="grow">{label}</span>
      {button(less, onTV ? 'left' : icons[0], onLess)}
      <output>{value}</output>
      {button(more, onTV ? 'right' : icons[1], onMore)}
    </div>
  );
}

// SubtitleStyle is the look of subtitles, or, with adjust, their size and place and
// the delay of the one that is on. They are apart because together they don't fit on
// a phone that lies down.
function SubtitleStyle({ adjust, style, delay, onChange, onDelay }) {
  const words = strings.play;
  const set = (more) => onChange({ ...style, ...more });
  const timing = delay === null
    ? <div class="stepper"><span class="grow">{words.delay}</span><span class="small muted">{words.delayOff}</span></div>
    : <Stepper label={words.delay} value={delayText(delay)} less={words.earlier} more={words.later}
      onLess={() => onDelay(cleanDelay(delay - stepDelay))} onMore={() => onDelay(cleanDelay(delay + stepDelay))} />;
  const usual = (more) => <button type="button" class="small plain" onClick={more}>{words.usual}</button>;
  if (!adjust) return (
    <div class="sub-style">
      {lookOptions.map(([key, label, all]) => (
        <Stepper key={key} label={label} value={all[chosen(style, key, all)].label} icons={['left', 'right']}
          less={fillIn(words.optionBefore, { what: label })} more={fillIn(words.optionAfter, { what: label })}
          onLess={() => set({ [key]: other(style, key, all, -1) })} onMore={() => set({ [key]: other(style, key, all, 1) })} />
      ))}
      {usual(() => set(usualLook))}
    </div>
  );
  return (
    <div class="sub-style">
      {onTV && timing /* what you come for while you watch */}
      <Stepper label={words.size} value={`${style.size}%`} less={words.smaller} more={words.bigger}
        onLess={() => set({ size: Math.max(50, style.size - 10) })} onMore={() => set({ size: Math.min(300, style.size + 10) })} />
      <Stepper label={words.height} value={`${style.position}%`} less={words.lower} more={words.higher} icons={['down', 'up']}
        onLess={() => set({ position: Math.max(0, style.position - 2) })} onMore={() => set({ position: Math.min(90, style.position + 2) })} />
      {!onTV && timing}
      {usual(() => { set({ size: usualStyle.size, position: usualStyle.position }); if (delay) onDelay(0); })}
    </div>
  );
}

// Subtitles are the choice of one and, beside it, how it looks: a file can have
// so many that nobody finds what is above or below them. tools are the buttons to
// download one and to take out its tags, and close is a button beside the tabs.
export function Subtitles({ p, value, tab, onTab, onPick, tools, close, ...looks }) {
  const words = strings.play;
  if (!p.subtitles.length) return <><p class="muted">{words.noSubtitles}</p>{tools}</>;
  const track = p.subtitles.find((t) => t.index === value);
  return (
    <>
      <div class="sub-tabs"><Seg label={words.subtitles} options={[['choose', words.choose], ['adjust', words.adjust], ['looks', words.looks]]} value={tab} onChange={onTab} />{close}</div>
      {tab === 'choose' && tools}
      {tab === 'choose' && <Choice label={words.subtitles} options={subtitleOptions(p)} value={value} onPick={onPick} />}
      {tab !== 'choose' && (track?.image ? <p class="muted">{words.noLooks}</p> : <SubtitleStyle {...looks} adjust={tab === 'adjust'} delay={track ? looks.delay : null} />)}
    </>
  );
}

const subtitleOptions = (p) => [[-1, 'Off'], ...p.subtitles.map((t) => [t.index, trackName(t), t.image ? 'Goes into the picture, which converts it' : ''])];

// Details tells what is in the file, what is sent and why that differs. more
// are rows for this screen alone.
export function Details({ p, more = [] }) {
  const { file, sent, reasons } = p.details;
  const both = (name, a, b) => a && [name, a === b || !b ? a : <>{a}<br /><span class="becomes">becomes {b}</span></>];
  const rows = [
    ['Why', reasons.length > 0 && [...new Set(reasons.map((r) => r.text))].map((t) => <span key={t} class="block">{t}.</span>)],
    both('Picture', file.video, sent.video), both('Sound', file.audio, sent.audio),
    both('File', file.container, sent.container), both('Bit rate', bitRate(file.bitrate), bitRate(sent.bitrate)), ...more,
  ].filter((r) => r && r[1]);
  return (
    <div class="play-details">
      <p>{howSent(p)}</p>
      <dl>{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
    </div>
  );
}

// Slider is the time line.
export function Slider({ value, max, buffered = 0, onChange, onHold }) {
  const [held, setHeld] = useState(null);
  const now = held ?? value;
  const letGo = () => { if (held !== null) { onChange(held); setHeld(null); onHold?.(false); } };
  return (
    <div class="timeline">
      <span>{clock(now)}</span>
      <input type="range" min={0} max={Math.max(1, Math.floor(max))} step={1} value={now} aria-label="Position" aria-valuetext={`${spoken(now)} of ${spoken(max)}`}
        style={{ '--at': `${(now / Math.max(1, max)) * 100}%`, '--ready': `${(buffered / Math.max(1, max)) * 100}%` }}
        onInput={(e) => { setHeld(Number(e.currentTarget.value)); onHold?.(true); }} onChange={letGo} onPointerUp={letGo} />
      <span>{clock(max)}</span>
    </div>
  );
}

// useAim goes through the video with a remote: you hold an arrow to go far. The
// video follows once you let go, as the player of a TV takes a moment for each
// jump. It gives where you are going, or null, and steer(way, more).
export function useAim(video, seek, duration) {
  const [aim, setAim] = useState(null);
  const aiming = useRef({ to: null, n: 0, timer: 0 });
  const steer = (way, more) => {
    const a = aiming.current;
    a.n = more ? a.n + 1 : 0;
    a.to = Math.min(Math.max(0, (a.to ?? video.current.currentTime) + way * (a.n > 24 ? 60 : a.n > 8 ? 30 : 10)), Math.max(0, duration - 1));
    setAim(a.to);
    clearTimeout(a.timer);
    a.timer = setTimeout(() => { seek(a.to); a.to = null; setAim(null); }, 600);
  };
  useEffect(() => () => clearTimeout(aiming.current.timer), []);
  return [aim, steer];
}
