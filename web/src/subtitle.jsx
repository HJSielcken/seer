// What a subtitle says, and what is in it for the hearing-impaired.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { useFetch } from './hooks.js';
import { Error, Spinner } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { languageName, plural } from './format.js';

// Formatting like <i> only distracts here.
const plain = (text) => text.replace(/<\/?[a-z][^>\n]*>|\{\\[^}\n]*\}/gi, '');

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
export function SubtitleView({ f, lang, onClose }) {
  const name = languageName(lang);
  const path = `/files/${f.id}/subtitles/${lang}`;
  const { data, error, loading, reload } = useFetch(`${path}/content`, 0, { fresh: true });
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  useEffect(() => {
    if (!data?.reading) return;
    const t = setTimeout(reload, 1000);
    return () => clearTimeout(t);
  }, [data]);
  const change = async (what, done) => {
    setBusy(true); setErr(null);
    try { await api.post(`${path}/${what}`); toast(done); onClose(); } catch (e) { setErr(e); setBusy(false); }
  };
  const ready = data && !data.reading;
  const cues = !ready ? [] : all || !data.tagged ? data.cues : data.cues.filter((c) => c.parts);
  return (
    <Modal label={`${name} subtitles`} class="picker" onClose={onClose}>
      <div class="picker-head">
        <div><h2>{name} subtitles</h2><span class="muted small wrap">{data?.name || f.path.split('/').pop()}</span></div>
        <button class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      <Error error={error || err} />
      {ready && (
        <div class="picker-bar">
          <p>{!data.tagged ? 'No hearing-impaired tags found.'
            : `${data.tagged} of ${plural(data.cues.length, 'line')} ${data.tagged === 1 ? 'has' : 'have'} hearing-impaired tags.${data.cleaned ? ' The cleaned version is in use.' : ''}`}</p>
          {data.tagged > 0 && <button class="plain" onClick={() => setAll(!all)}>{all ? 'Show only changes' : 'Show whole file'}</button>}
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
