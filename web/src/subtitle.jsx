// The subtitles of a file: all of them, and what one says with what is in it
// for the hearing-impaired.
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch } from './hooks.js';
import { Check, Error, Spinner } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { languageName, plural } from './format.js';

// Formatting like <i> only distracts here.
const plain = (text) => text.replace(/<\/?[a-z][^>\n]*>|\{\\[^}\n]*\}/gi, '');

// subtitleURL is the address of one subtitle of a file, or of an action on it.
const subtitleURL = (f, key, action = '') => `/files/${f.id}/subtitle${action && `/${action}`}?key=${encodeURIComponent(key)}`;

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
function SubtitleView({ f, item, onClose }) {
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

function LanguageSelect({ value, wanted, onChange }) {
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

// ManageTab lists every subtitle of a file, to open, clean or delete, and adds
// your own.
function ManageTab({ f, wanted, list: { data, error, loading }, changed, onView }) {
  const [lang, setLang] = useState(wanted[0] || 'en');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const input = useRef();
  const nameOf = (s) => (s.lang ? languageName(s.lang) : 'Unknown language');
  const act = async (fn) => {
    setBusy(true); setErr(null);
    try { await fn(); changed(); } catch (e) { setErr(e); }
    setBusy(false);
  };
  const remove = async (s) => {
    // seer looks for a language again once nothing is left in it.
    const last = wanted.includes(s.lang) && !data.items.some((x) => x !== s && x.lang === s.lang && !x.loose && !x.forced);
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
  const allow = (b) => act(async () => {
    await api.del(subtitleURL(f, b.hash, 'block'));
    toast('seer can download these subtitles again.');
  });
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
    <>
      <Error error={error || err} />
      <div class="picker-list">
        {loading && <Spinner />}
        {data && !data.items.length && <p class="muted">This file has no subtitles yet.</p>}
        {data?.items.map((s) => (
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
              {s.text && <button disabled={busy} onClick={() => onView(s)}>{s.hi ? 'Remove HI tags' : 'Open'}</button>}
              {s.source !== 'embedded' && <button class="icon" disabled={busy} aria-label={`Delete ${s.name}`} title="Delete" onClick={() => remove(s)}><Icon name="trash" /></button>}
            </div>
          </div>
        ))}
        {data?.blocked.length > 0 && (
          <section class="blocked">
            <h3>Blacklisted</h3>
            <p class="muted small">seer doesn't download these by itself, for any file.</p>
            {data.blocked.map((b) => (
              <div class="release subtitle" key={b.hash}>
                <div>
                  <strong>{nameOf(b)}</strong>
                  <div class="muted small wrap">{[b.provider, b.release || b.name].filter(Boolean).join(' · ')}</div>
                </div>
                <button disabled={busy} onClick={() => allow(b)}>Take off blacklist</button>
              </div>
            ))}
          </section>
        )}
      </div>
      <div class="picker-foot">
        <LanguageSelect value={lang} wanted={wanted} onChange={setLang} />
        <input ref={input} type="file" accept=".srt,application/x-subrip,text/plain" hidden onChange={add} />
        <button class="primary" disabled={busy} onClick={() => input.current.click()}><Icon name="plus" size={16} />Add your own .srt</button>
      </div>
    </>
  );
}

// SearchTab lists what the subtitle sites have for a file, best match first.
function SearchTab({ f, first, wanted, canFind, there: has, onClose, onDone }) {
  const [lang, setLang] = useState(first);
  const there = has(lang);
  const name = languageName(lang);
  const { data, error, loading } = useFetch(canFind ? `/files/${f.id}/subtitles/${lang}` : null, 0, { fresh: true });
  const [busy, setBusy] = useState(null);
  const [err, setErr] = useState(null);
  const choose = async (s) => {
    setBusy(s); setErr(null);
    let key;
    try { ({ key } = await api.post(`/files/${f.id}/subtitles/${lang}`, s)); toast(`${name} subtitles added.`); } catch (e) { setErr(e); setBusy(null); return; }
    // With hearing-impaired tags, show them right away.
    const v = await api.get(subtitleURL(f, key)).catch(() => null);
    onDone(v && (v.hi || v.cleaned) ? { key, lang } : null);
  };
  return (
    <>
      {canFind && <div class="picker-bar"><LanguageSelect value={lang} wanted={wanted} onChange={(l) => { setErr(null); setLang(l); }} /></div>}
      <Error error={error || err} />
      <div class="picker-list">
        {canFind && there && <p>This file already has {name} subtitles next to it. seer doesn't replace those. Delete them first under Manage.</p>}
        {!canFind && (
          <p>No subtitle site is turned on. {can('manage_settings')
            ? <a href="#/settings/subtitles" onClick={onClose}>Turn one on in Settings</a> : 'Ask your administrator to turn one on.'}</p>
        )}
        {canFind && loading && <Spinner />}
        {data && !data.length && <p class="muted">No {name} subtitles found for this file.</p>}
        {data?.map((s) => (
          <div class="release" key={`${s.provider} ${s.id}`}>
            <div>
              <strong class="wrap">{s.release || 'Unknown release'}</strong>
              <div class="stats muted small">
                <span>{s.provider}</span>
                <span>{Math.floor(s.score)}% match</span>
                {s.rating > 0 && <span>{`★ ${s.rating.toFixed(1)}${s.votes ? ` (${plural(s.votes, 'vote')})` : ''}`}</span>}
                {s.downloads > 0 && <span>{plural(s.downloads, 'download')}</span>}
                {s.hashMatch && <span class="good">Made for this file</span>}
                {s.trusted && <span>Trusted uploader</span>}
                {s.hearingImpaired && <span class="tag" title="For the hearing-impaired. You can take the tags out after downloading.">HI</span>}
                {s.blocked && <span class="bad" title="seer doesn't download it by itself. Choosing it takes it off the blacklist.">Blacklisted</span>}
                {s.uncertain && <span class="bad">Maybe another episode</span>}
                {s.machineMade && <span class="bad">Machine translated</span>}
              </div>
            </div>
            <button disabled={busy != null || there} onClick={() => choose(s)}>{busy === s ? 'Adding…' : 'Choose'}</button>
          </div>
        ))}
      </div>
    </>
  );
}

// Subtitles is the dialog about the subtitles of a file: what is there, and
// what can be found. With find it opens on searching in that language.
export function Subtitles({ f, find, wanted, canFind, onClose, reload }) {
  const list = useFetch(`/files/${f.id}/subtitles`, 0, { fresh: true });
  const [tab, setTab] = useState(find ? 'search' : 'manage');
  const [viewing, setViewing] = useState(null);
  const changed = () => { list.reload(); reload(); };
  const missing = wanted.find((l) => !f.subtitles?.[l] || f.subtitles[l] === 'missing');
  const there = (lang) => !!list.data?.items.some((s) => s.source !== 'embedded' && !s.loose && s.lang === lang);
  return (
    <Modal label="Subtitles" class="picker" onClose={onClose}>
      <div class="picker-head">
        <div><h2>Subtitles</h2><span class="muted small wrap">{f.path.split('/').pop()}</span></div>
        <button class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      <div class="picker-bar">
        <div class="seg" role="group" aria-label="Subtitles">
          <button aria-pressed={tab === 'manage'} onClick={() => setTab('manage')}>Manage</button>
          <button aria-pressed={tab === 'search'} onClick={() => setTab('search')}>Search</button>
        </div>
      </div>
      {tab === 'manage' ? <ManageTab f={f} wanted={wanted} list={list} changed={changed} onView={setViewing} />
        : <SearchTab f={f} first={find || missing || wanted[0] || 'en'} wanted={wanted} canFind={canFind} there={there} onClose={onClose}
          onDone={(open) => { setTab('manage'); setViewing(open); changed(); }} />}
      {viewing && <SubtitleView f={f} item={viewing} onClose={() => { setViewing(null); changed(); }} />}
    </Modal>
  );
}
