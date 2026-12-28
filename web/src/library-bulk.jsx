// Changing one or several titles of the library.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { BetterDialog, QualityDialog, qualityName } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';
import { Menu } from './menu.jsx';
import { monitorChoices } from './monitor.jsx';
import { plural } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.library;

// what names one title, and counts several.
const what = (titles) => (titles.length === 1 ? titles[0].title : plural(titles.length, 'title'));

// each does something to every title, one after the other, and returns the
// ones it failed for.
async function each(titles, act, onStep) {
  const failed = [];
  for (const [i, m] of titles.entries()) {
    onStep(fill(w.step, { i: i + 1, n: titles.length }));
    try { await act(m); } catch (e) { failed.push({ m, message: e.message }); }
  }
  return failed;
}

function MonitorDialog({ titles, onChoose, onClose }) {
  const [choice, setChoice] = useState('future');
  const series = titles.filter((m) => m.type === 'tv').length;
  return (
    <Modal title={fill(w.turnOnFor, { titles: what(titles) })} class="ask" onClose={onClose}>
      {titles.length > 1 && <p>{fill(w.whichEpisodes, { n: series })}</p>}
      <div role="radiogroup" aria-label="What to download of the series">
        {Object.entries(monitorChoices).map(([k, [label, hint]]) => (
          <label class="manage-option" key={k}>
            <input type="radio" name="bulk-monitor" checked={choice === k} onChange={() => setChoice(k)} />
            <span><strong>{label}</strong>{hint && <span class="muted small">{hint}</span>}</span>
          </label>
        ))}
      </div>
      <div class="actions"><button class="plain" onClick={onClose}>Cancel</button><button class="primary" onClick={() => onChoose(choice)}>Turn on</button></div>
    </Modal>
  );
}

function BulkQuality({ titles, onChoose, onClose }) {
  // Movies and series follow a list of their own in Settings. A title of each says which.
  const of = (type) => titles.find((m) => m.type === type)?.id;
  const movies = useFetch(of('movie') ? `/media/${of('movie')}` : null).data?.defaultResolutions;
  const series = useFetch(of('tv') ? `/media/${of('tv')}` : null).data?.defaultResolutions;
  const now = [movies, series].filter((l) => l?.length).map(qualityName);
  const inSettings = !now.length ? '' : now[1] && now[0] !== now[1] ? `Now ${now[0]} for movies, and ${now[1]} for series.` : `Now ${now[0]}.`;
  return <QualityDialog confirm about={fill(w.filesStay, { titles: what(titles) })} value={titles.length === 1 ? titles[0].resolutions : undefined} inSettings={inSettings} onSave={onChoose} onClose={onClose} />;
}

// useChange changes titles, asking first where needed: change(titles, act),
// with act on, off, quality, better or remove. onDone gets the ids it failed for.
export function useChange(onDone) {
  const [asking, setAsking] = useState(null); // {titles, act}: on, quality or better
  const [step, setStep] = useState(''); // how far a change is
  const run = async (titles, act, done) => {
    setAsking(null);
    const failed = await each(titles, act, setStep);
    setStep('');
    const worked = titles.filter((m) => !failed.some((f) => f.m === m));
    if (worked.length) toast(fill(done, { titles: what(worked) }));
    if (failed.length) toast(fill(w.failed, { titles: failed.map((f) => `${f.m.title} (${f.message.replace(/\.$/, '')})`).join(', ') }), true);
    onDone?.(failed.map((f) => f.m.id));
  };
  const patch = (body) => (m) => api.patch(`/media/${m.id}`, body(m));
  const turnOn = (titles, monitor) => run(titles, patch((m) => (m.type === 'tv' ? { monitored: true, monitor } : { monitored: true })), w.autoOn);
  const remove = async (titles) => {
    const names = titles.slice(0, 8).map((m) => m.title).join(', ');
    const downloads = titles.reduce((n, m) => n + m.downloading, 0);
    const about = titles.length === 1 ? strings.title.removeText
      : fill(w.removeText, { titles: titles.length > 8 ? fill(w.andMore, { titles: names, n: titles.length - 8 }) : names });
    const yes = await ask({ title: fill(w.removeSome, { titles: what(titles) }),
      text: downloads > 0 ? `${about} ${fill(strings.title.removeCancels, { downloads: plural(downloads, 'download') })}` : about,
      options: [{ label: strings.common.remove, value: true, kind: 'delete' }] });
    if (yes) run(titles, (m) => api.del(`/media/${m.id}`), w.removed);
  };
  const change = (titles, act) => {
    if (act === 'remove') remove(titles);
    else if (act === 'off') run(titles, patch(() => ({ monitored: false })), w.autoOff);
    else if (act === 'on' && !titles.some((m) => m.type === 'tv')) turnOn(titles);
    else setAsking({ titles, act });
  };
  const close = () => setAsking(null);
  const dialog = asking && (asking.act === 'on'
    ? <MonitorDialog titles={asking.titles} onClose={close} onChoose={(choice) => turnOn(asking.titles, choice)} />
    : asking.act === 'better' ? <BetterDialog confirm about={what(asking.titles)} value={asking.titles.length === 1 ? asking.titles[0].upgrades : ''} onClose={close}
      onSave={(upgrades) => run(asking.titles, patch(() => ({ upgrades })), w.betterChanged)} />
    : <BulkQuality titles={asking.titles} onClose={close} onChoose={(resolutions) => run(asking.titles, patch(() => ({ resolutions })), w.qualityChanged)} />);
  return { change, step, dialog };
}

// BulkBar says how many titles are selected and what you can do with them, in
// the order of the menu of one title.
export function BulkBar({ titles, total, step, onAll, onNone, onStop, onAct }) {
  const none = !titles.length || !!step;
  const button = (icon, label, run, disabled, text) => <button type="button" class="icon plain" aria-label={label} title={label} disabled={disabled} onClick={run}><Icon name={icon} size={20} />{text && <span>{text}</span>}</button>;
  return (
    <div class="savebar bulkbar" role="region" aria-label={w.selection}>
      {button('x', w.stopSelecting, onStop, !!step)}
      <span class="grow" role="status">{step || <><span aria-hidden="true">{titles.length}</span><span class="sr">{titles.length ? fill(w.chosen, { n: titles.length }) : w.noneChosen}</span></>}</span>
      {!step && <>
      {titles.length < total ? button('all', w.selectAll, onAll, false, strings.common.all) : button('select', w.selectNone, onNone, none, strings.common.none)}
      <Menu small icon="activity" label={strings.title.autoDownload} text={strings.title.autoDownload} disabled={none} items={[
        { label: strings.title.turnOn, icon: 'activity', run: () => onAct('on') },
        { label: strings.title.turnOff, icon: 'activity', run: () => onAct('off') },
      ]} />
      <Menu small icon="settings" label={strings.quality.short} text={strings.quality.short} disabled={none} items={[
        { label: strings.quality.title, icon: 'settings', run: () => onAct('quality') },
        { label: strings.better.title, icon: 'up', run: () => onAct('better') },
      ]} />
      {button('trash', strings.common.remove, () => onAct('remove'), none, strings.common.remove)}
      </>}
    </div>
  );
}
