// Problems people report about a title, and their answers.
import { useState } from 'preact/hooks';
import { api, can, session } from './api.js';
import { useFetch, useParam } from './hooks.js';
import { Check, Error, Filters, Skeleton, Thumb } from './components.jsx';
import { ask, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Note, NoteField } from './note.jsx';
import { ago, epCode } from './format.js';

const kinds = [['audio', 'Wrong audio', 'Another language, out of sync, or no sound.'], ['subtitles', 'Bad subtitles', 'Missing, out of sync, or in the wrong language.'],
  ['video', 'Broken or bad video', 'It stops, it looks bad, or it is something else.'], ['other', 'Something else', 'Tell what it is below.']];
const kindName = (k) => kinds.find(([x]) => x === k)?.[1] || k;
const mine = (p) => p.userId === session.user?.id;

// ---------------------------------------------------------------- on a title page

function Report({ media: m, episodes, onClose }) {
  const [kind, setKind] = useState('');
  const [season, setSeason] = useState('');
  const [episode, setEpisode] = useState('');
  const [text, setText] = useState('');
  const [tell, setTell] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const have = episodes.filter((e) => e.hasFile);
  const seasons = [...new Set(have.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const send = async () => {
    setBusy(true); setErr(null);
    try {
      await api.post('/problems', { mediaId: m.id, kind, text, tell, season: season === '' ? null : Number(season), episode: episode === '' ? null : Number(episode) });
      toast('Reported. You can follow it under Problems.');
      onClose();
    } catch (e) { setErr(e); setBusy(false); }
  };
  return (
    <Note title="Report a problem" about={m.title} busy={busy} onClose={onClose}
      foot={<><button disabled={busy} onClick={onClose}>Cancel</button><button class="primary" disabled={busy || !kind || (kind === 'other' && !text.trim())} onClick={send}>{busy ? 'Sending…' : 'Report'}</button></>}>
      <Error error={err} />
      {seasons.length > 0 && (
        <div class="fields problem-where">
          <label class="field"><span class="field-label">Season</span>
            <select value={season} onChange={(e) => { setSeason(e.currentTarget.value); setEpisode(''); }}>
              <option value="">The whole series</option>
              {seasons.map((n) => <option key={n} value={n}>{n === 0 ? 'Specials' : `Season ${n}`}</option>)}
            </select></label>
          <label class="field"><span class="field-label">Episode</span>
            <select value={episode} disabled={season === ''} onChange={(e) => setEpisode(e.currentTarget.value)}>
              <option value="">All episodes</option>
              {have.filter((e) => e.season === Number(season)).map((e) => <option key={e.id} value={e.episode}>{e.episode}. {e.title}</option>)}
            </select></label>
        </div>
      )}
      <div role="radiogroup" aria-label="What is wrong">
        {kinds.map(([k, l, about]) => (
          <label class="manage-option" key={k}>
            <input type="radio" name="problem" checked={kind === k} onChange={() => setKind(k)} />
            <span><strong>{l}</strong><span class="muted small">{about}</span></span>
          </label>
        ))}
      </div>
      <NoteField label={<>What happens? {kind !== 'other' && <span class="muted">(optional)</span>}</>} value={text} onInput={setText} placeholder="From minute 12 the sound is two seconds late." />
      <Check label="Send me a message when there is an answer" checked={tell} onChange={setTell} />
    </Note>
  );
}

// ReportProblem is the button, for a title you have something of.
export function ReportProblem({ media: m, episodes = [] }) {
  const [open, setOpen] = useState(false);
  if (!m.hasFile && !episodes.some((e) => e.hasFile)) return null;
  return (
    <>
      <button onClick={() => setOpen(true)}><Icon name="warn" size={16} />Report a problem</button>
      {open && <Report media={m} episodes={episodes} onClose={() => setOpen(false)} />}
    </>
  );
}

// TitleProblems lists the open problems of one title, and your own that were
// answered.
export function TitleProblems({ mediaId }) {
  const { data } = useFetch(`/problems?media=${mediaId}`, 60000);
  const list = (data || []).filter((p) => p.status === 'open' || (mine(p) && Date.now() - new Date(p.answeredAt) < 14 * 86400000));
  if (!list.length) return null;
  return (
    <>
      <h2>Problems</h2>
      <div class="rows">{list.map((p) => <Problem key={p.id} p={p} />)}</div>
    </>
  );
}

// ---------------------------------------------------------------- one problem

function Answer({ p, onClose }) {
  const [text, setText] = useState(p.answer);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const send = async (solved) => {
    setBusy(true); setErr(null);
    try {
      await api.post(`/problems/${p.id}/answer`, { answer: text, solved });
      toast(solved ? 'Problem solved.' : 'Answer saved.');
      onClose();
    } catch (e) { setErr(e); setBusy(false); }
  };
  return (
    <Note title={`Answer ${p.userName}`} about={`${p.media.title}${where(p)} · ${kindName(p.kind)}`} busy={busy} onClose={onClose}
      foot={<><button disabled={busy || !text.trim()} onClick={() => send(false)}>Only answer</button><button class="primary" disabled={busy} onClick={() => send(true)}><Icon name="check" size={16} />Solved</button></>}>
      <Error error={err} />
      {p.text && <p class="note">{p.text}</p>}
      <NoteField focus label={<>Answer <span class="muted">(optional when it's solved)</span></>} value={text} onInput={setText} placeholder="There is a better version now." />
    </Note>
  );
}

const where = (p) => (p.season == null ? '' : ` ${epCode(p.season, p.episode)}`);

// Problem is a row. With a title it stands on its own page.
function Problem({ p, titled }) {
  const [answering, setAnswering] = useState(false);
  const manage = can('manage_library');
  const solved = p.status === 'solved';
  const run = async (fn, done) => { try { await fn(); toast(done); } catch (e) { toast(e.message, true); } };
  const takeBack = async () => {
    if (await ask({ title: 'Take back this report?', text: `${p.media.title}${where(p)} · ${kindName(p.kind)}`, options: [{ label: 'Take back', value: true, kind: 'delete' }] })) await run(() => api.del(`/problems/${p.id}`), 'Report taken back.');
  };
  return (
    <article class="row-item">
      {titled && <Thumb path={p.media.posterPath} />}
      <div class="grow">
        <div>{titled && <><a href={`#/media/${p.mediaId}`}><strong>{p.media.title}</strong></a>{' '}</>}<span class={titled ? 'muted' : ''}>{[where(p).trim(), kindName(p.kind)].filter(Boolean).join(' · ')}</span></div>
        <div class="muted small">Reported by <strong class="who">{mine(p) ? 'you' : p.userName}</strong> · {ago(p.createdAt)}</div>
        {p.text && <p class="note">{p.text}</p>}
        {(p.answer || solved) && <div class="answer"><span class="muted small">{solved ? 'Solved' : 'Answered'} by <strong class="who">{p.answeredBy}</strong> · {ago(p.answeredAt)}</span>{p.answer && <p class="note">{p.answer}</p>}</div>}
        <div class="inline"><span class={`tag ${solved ? 'have' : 'missing'}`}>{solved ? 'Solved' : 'Open'}</span></div>
      </div>
      <div class="actions">
        {manage && !solved && <button class="primary" onClick={() => setAnswering(true)}>Answer</button>}
        {manage && solved && <button onClick={() => run(() => api.post(`/problems/${p.id}/answer`, { answer: p.answer, solved: false }), 'The problem is open again.')}>Open again</button>}
        {mine(p) && !solved && <button class="danger" onClick={takeBack}>Take back</button>}
      </div>
      {answering && <Answer p={p} onClose={() => setAnswering(false)} />}
    </article>
  );
}

// ---------------------------------------------------------------- the page

export function Problems() {
  const manage = can('manage_library');
  const { data, error } = useFetch('/problems', 30000);
  const [chosen, setShow] = useParam('show', 'open');
  const views = { open: (p) => p.status === 'open', solved: (p) => p.status === 'solved', mine, all: () => true };
  const show = views[chosen] ? chosen : 'open';
  const n = (k) => data?.filter(views[k]).length;
  const list = (data || []).filter(views[show]);
  return (
    <section class="with-side">
      <div class="page-head"><h1>{manage ? 'Problems' : 'My problems'}</h1></div>
      <aside class="side-col" aria-label="Summary and filters">
        <Filters label="Show" value={show} onChange={setShow} options={[['open', 'Open', n('open')], ['solved', 'Solved', n('solved')],
          manage && ['mine', 'Reported by me', n('mine')], ['all', 'All', n('all')]].filter(Boolean)} />
        <p class="muted">Is something wrong with a title you have? Open it and choose “Report a problem”.</p>
      </aside>
      <div class="main-col">
        <Error error={error} />
        {!data && !error && <Skeleton kind="rows" />}
        {data && !list.length && <p class="muted">{show === 'open' ? 'No open problems.' : show === 'solved' ? 'No solved problems.' : 'No problems reported.'}</p>}
        <div class="rows" hidden={!list.length}>{list.map((p) => <Problem key={p.id} p={p} titled />)}</div>
      </div>
    </section>
  );
}
