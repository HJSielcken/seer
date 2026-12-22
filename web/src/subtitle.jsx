// The subtitles of a file: all of them, and what one says with what is in it
// for the hearing-impaired.
import { useEffect, useRef, useState } from 'preact/hooks';
import { api } from './api.js';
import { useFetch } from './hooks.js';
import { Check, Error, Spinner } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { languageName, plural } from './format.js';

// Formatting like <i> only distracts here.
const plain = (text) => text.replace(/<\/?[a-z][^>\n]*>|\{\\[^}\n]*\}/gi, '');

// subtitleURL is the address of one subtitle of a file, or of an action on it.
export const subtitleURL = (f, key, action = '') => `/files/${f.id}/subtitle${action && `/${action}`}?key=${encodeURIComponent(key)}`;

function Cue({ c }) {
  return (
    <div class="cue">
      <time>{c.start.split(',')[0]}</time>
      {!c.parts ? <p>{plain(c.text)}</p> : (
        <>
          <p>{c.parts.map((p, i) => (p.removed ? <del key={i}>{plain(p.text)}</del> : plain(p.text)))}</p>
          <p class={`after ${c.clean ? '' : 'muted'}`}>{plain(c.clean || '') || 'Nothing left, removed'}</p>
        </>
      )}
    </div>
  );
}

// SubtitleView shows the lines with tags struck out and what is left of them,
// and switches between the original and the cleaned version.
export function SubtitleView({ f, item, onClose }) {
  const title = item.lang ? `${languageName(item.lang)} subtitles` : 'Subtitles';
  const { data, error, loading, reload } = useFetch(subtitleURL(f, item.key), 0, { fresh: true });
  const [changes, setChanges] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  useEffect(() => {
    if (!data?.reading) return;
    const t = setTimeout(reload, 1000);
    return () => clearTimeout(t);
  }, [data]);
  const change = async (what, done) => {
    setBusy(true); setErr(null);
    try { await api.post(subtitleURL(f, item.key, what)); toast(done); onClose(); } catch (e) { setErr(e); setBusy(false); }
  };
  const ready = data && !data.reading;
  const cues = !ready ? [] : !changes || !data.tagged ? data.cues : data.cues.filter((c) => c.parts);
  return (
    <Modal label={title} class="picker" onClose={onClose}>
      <div class="picker-head">
        <div><h2>{title}</h2><span class="muted small wrap">{data?.name || f.path.split('/').pop()}</span></div>
        <button class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      <Error error={error || err} />
      {ready && (
        <div class="picker-bar">
          <p>{!data.tagged ? 'No hearing-impaired tags found.'
            : `${data.tagged} of ${plural(data.cues.length, 'line')} ${data.tagged === 1 ? 'has' : 'have'} hearing-impaired tags.${data.cleaned ? ' The cleaned version is in use.' : ''}`}</p>
          {data.tagged > 0 && <Check label="Only show changes" checked={changes} onChange={setChanges} />}
        </div>
      )}
      <div class="picker-list">
        {loading && <Spinner />}
        {data?.reading && <><Spinner /><p class="muted">Reading the subtitles from the video{data.progress > 0 ? `, ${Math.round(data.progress * 100)}%` : ''}. A large video can take a few minutes. You can close this and come back.</p></>}
        {cues.map((c, i) => <Cue key={i} c={c} />)}
      </div>
      {ready && data.tagged > 0 && (
        <div class="picker-foot">
          {data.cleaned
            ? <button disabled={busy} onClick={() => change('restore', 'The original subtitles are back.')}>Restore original</button>
            : <button class="primary" disabled={busy} onClick={() => change('clean', 'The cleaned subtitles are in use.')}>Use cleaned version</button>}
        </div>
      )}
    </Modal>
  );
}

// The languages to choose from, next to the ones in Settings.
const allLanguages = ['ar', 'bg', 'bn', 'bs', 'ca', 'cs', 'da', 'de', 'el', 'en', 'es', 'et', 'eu', 'fa', 'fi', 'fr', 'gl', 'he', 'hi', 'hr',
  'hu', 'id', 'is', 'it', 'ja', 'ka', 'ko', 'lt', 'lv', 'mk', 'ms', 'nl', 'no', 'pl', 'pt-br', 'pt-pt', 'ro', 'ru', 'sk', 'sl', 'sq', 'sr',
  'sv', 'ta', 'te', 'th', 'tl', 'tr', 'uk', 'ur', 'vi', 'zh-cn', 'zh-tw'];

export function LanguageSelect({ value, wanted, onChange }) {
  const option = (l) => <option key={l} value={l}>{languageName(l)}</option>;
  const others = allLanguages.filter((l) => !wanted.includes(l)).sort((a, b) => languageName(a).localeCompare(languageName(b)));
  return (
    <label class="picker-language">Language
      <select value={value} onChange={(e) => onChange(e.currentTarget.value)}>
        <optgroup label="Your languages">{wanted.map(option)}</optgroup>
        <optgroup label="Other languages">{others.map(option)}</optgroup>
      </select>
    </label>
  );
}

const sources = { embedded: 'In the video', sidecar: 'Separate file', downloaded: 'Downloaded by seer', cleaned: 'Cleaned, without hearing-impaired tags' };

const base64 = (file) => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(r.result.slice(r.result.indexOf(',') + 1));
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

// ManageSubtitles lists every subtitle of a file, to open, clean or delete,
// and adds your own.
export function ManageSubtitles({ f, wanted, onClose, reload: reloadTitle }) {
  const { data, error, loading, reload } = useFetch(`/files/${f.id}/subtitles`, 0, { fresh: true });
  const [viewing, setViewing] = useState(null);
  const [lang, setLang] = useState(wanted[0] || 'en');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const input = useRef();
  const nameOf = (s) => (s.lang ? languageName(s.lang) : 'Unknown language');
  const changed = () => { reload(); reloadTitle(); };
  const act = async (fn) => {
    setBusy(true); setErr(null);
    try { await fn(); changed(); } catch (e) { setErr(e); }
    setBusy(false);
  };
  const remove = async (s) => {
    // seer looks for a language again once nothing is left in it.
    const last = wanted.includes(s.lang) && !data.some((x) => x !== s && x.lang === s.lang && !x.loose && !x.forced);
    const text = [`${s.name} is deleted from disk. This can't be undone.`,
      last && `It is the last one in ${nameOf(s)}, so seer looks for another within a day${s.downloaded ? ' and may find the same one' : ''}.`,
      s.downloaded && 'Blacklist it if it is a bad one: seer then never downloads it by itself again.'].filter(Boolean).join(' ');
    const options = [{ label: 'Delete', value: 'delete', kind: 'danger' }];
    if (s.downloaded) options.unshift({ label: 'Delete and blacklist', value: 'block', kind: 'danger' });
    const how = await ask({ title: `Delete these ${s.lang ? `${nameOf(s)} ` : ''}subtitles?`, text, options });
    if (!how) return;
    act(async () => {
      await api.del(`${subtitleURL(f, s.key)}${how === 'block' ? '&block=1' : ''}`);
      toast(how === 'block' ? 'Subtitles deleted and blacklisted.' : 'Subtitles deleted.');
    });
  };
  const add = (e) => {
    const file = e.currentTarget.files[0];
    e.currentTarget.value = ''; // so the same file can be chosen again
    if (!file) return;
    if (file.size > 5e6) { setErr({ message: 'Choose a subtitle file of at most 5 MB.' }); return; }
    act(async () => {
      await api.post(`/files/${f.id}/subtitles/${lang}/upload`, { data: await base64(file) });
      toast(`${languageName(lang)} subtitles added.`);
    });
  };
  return (
    <Modal label="Manage subtitles" class="picker" onClose={onClose}>
      <div class="picker-head">
        <div><h2>Manage subtitles</h2><span class="muted small wrap">{f.path.split('/').pop()}</span></div>
        <button class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      <Error error={error || err} />
      <div class="picker-list">
        {loading && <Spinner />}
        {data && !data.length && <p class="muted">This file has no subtitles yet.</p>}
        {data?.map((s) => (
          <div class="release subtitle" key={s.key}>
            <div>
              <strong>{nameOf(s)}</strong>{' '}
              {s.hi && <span class="tag" title="For the hearing-impaired">HI</span>}{' '}
              {s.forced && <span class="tag" title="Only the lines in another language">Forced</span>}
              <div class="muted small wrap">{[sources[s.source], s.name].filter(Boolean).join(' · ')}</div>
              {s.loose && <div class="muted small">Not named after the video, so Jellyfin doesn't show it.</div>}
              {!s.text && <div class="muted small">Made of pictures or styled text, so seer can't open it.</div>}
            </div>
            <div class="inline">
              {s.text && <button disabled={busy} onClick={() => setViewing(s)}>{s.hi ? 'Remove HI tags' : 'Open'}</button>}
              {s.source !== 'embedded' && <button class="icon" disabled={busy} aria-label={`Delete ${s.name}`} title="Delete" onClick={() => remove(s)}><Icon name="trash" /></button>}
            </div>
          </div>
        ))}
      </div>
      <div class="picker-foot">
        <LanguageSelect value={lang} wanted={wanted} onChange={setLang} />
        <input ref={input} type="file" accept=".srt,application/x-subrip,text/plain" hidden onChange={add} />
        <button class="primary" disabled={busy} onClick={() => input.current.click()}><Icon name="plus" size={16} />Add your own .srt</button>
      </div>
      {viewing && <SubtitleView f={f} item={viewing} onClose={() => { setViewing(null); changed(); }} />}
    </Modal>
  );
}
