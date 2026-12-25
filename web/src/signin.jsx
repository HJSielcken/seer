// The sign-in page, and signing in a phone or a browser without a password.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { Error, Spinner } from './components.jsx';
import { Icon } from './icons.jsx';
import { QrCode } from './qr.jsx';
import { fill, strings } from './strings.js';
import { onTV, otherAddress } from './webos.js';

const words = strings.signIn;

// A QR holds a page of this server, so the camera of the phone can open it too:
// open.html hands it on to the app.
const pairLink = (kind, value) => `${new URL('./open.html', location.href.split('#')[0]).href}?${kind}=${value}`;

export function Login({ onDone, jellyfin }) {
  const [user, setUser] = useState('');
  const [pass, setPass] = useState('');
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try { onDone((await api.post('/auth/login', { username: user, password: pass })).user); } catch (e2) { setErr(e2); }
    setBusy(false);
  };
  return (
    <div class="login">
      <form onSubmit={submit}>
        <h1 class="logo">seer</h1>
        <p>{jellyfin ? words.withJellyfin : words.title}</p>
        <label class="field"><span class="field-label">{words.user}</span><input value={user} autocomplete="username" autofocus={!onTV} onInput={(e) => setUser(e.currentTarget.value)} /></label>
        <label class="field"><span class="field-label">{words.password}</span><input type="password" value={pass} autocomplete="current-password" onInput={(e) => setPass(e.currentTarget.value)} /></label>
        <Error error={err} />
        <button class="primary" disabled={busy || !user}>{busy ? words.busy : words.submit}</button>
        <OtherWays jellyfin={jellyfin} onDone={onDone} />
        {onTV && <button type="button" class="plain" onClick={otherAddress}>{words.otherAddress}</button>}
      </form>
    </div>
  );
}

// OtherWays shows a QR code for the app on a phone, or a code to enter in
// Jellyfin, and waits until one of them is used.
function OtherWays({ jellyfin, onDone }) {
  const [quick, setQuick] = useState(false); // whether Quick Connect is on in Jellyfin
  const [way, setWay] = useState('');
  const [shown, setShown] = useState(null);
  const [gone, setGone] = useState(false);
  const [err, setErr] = useState(null);
  useEffect(() => { if (jellyfin) api.get('/auth/quickconnect').then((a) => setQuick(a.enabled), () => {}); }, [jellyfin]);

  const start = async (w) => {
    setWay(w);
    setShown(null);
    setGone(false);
    setErr(null);
    try { setShown(await api.post(w === 'phone' ? '/auth/offer' : '/auth/quickconnect')); } catch (e) { setErr(e); }
  };
  // Nobody likes to type a password with a remote.
  useEffect(() => { if (onTV) start('phone'); }, []);
  useEffect(() => {
    if (!shown) return;
    let timer, stopped = false;
    const path = way === 'phone' ? '/auth/offer/collect' : '/auth/quickconnect/collect';
    const again = (ms) => { timer = setTimeout(collect, ms); };
    const collect = async () => {
      let a;
      try { a = await api.post(path, { id: shown.id, secret: shown.secret }); } catch (e) {
        if (stopped) return;
        // Without a connection it goes on; a refusal is an answer.
        if (e instanceof TypeError) again(4000); else { setShown(null); setErr(e); }
        return;
      }
      if (stopped) return;
      if (a.state === 'approved') onDone(a.user);
      else if (a.state === 'gone') setGone(true);
      else again(2000);
    };
    again(2000);
    return () => { stopped = true; clearTimeout(timer); };
  }, [shown]);

  return (
    <div class="other-ways">
      <span class="muted small">{words.orWithout}</span>
      <div class="actions">
        <button type="button" class="small" aria-pressed={way === 'phone'} onClick={() => start('phone')}>{words.withPhone}</button>
        {quick && <button type="button" class="small" aria-pressed={way === 'code'} onClick={() => start('code')}>{words.withCode}</button>}
      </div>
      <Error error={err} />
      {way && !err && (gone
        ? <p>{words.codeGone} <button type="button" class="link" onClick={() => start(way)}>{words.newCode}</button></p>
        : !shown ? <Spinner />
        : way === 'phone' ? <><QrCode text={pairLink('approve', shown.id)} label={words.withPhone} /><p class="small">{words.withPhoneHint}</p></>
        : <><strong class="sign-in-code">{shown.code}</strong><p class="small">{words.codeHint}</p></>)}
    </div>
  );
}

// ConnectPhone is the part of My settings that signs the app in.
export function ConnectPhone() {
  const [code, setCode] = useState(null);
  const [left, setLeft] = useState(0); // seconds
  const [err, setErr] = useState(null);
  const make = () => { setErr(null); api.post('/auth/pair').then(setCode, setErr); };
  useEffect(() => {
    if (!code) return;
    const tick = () => setLeft(Math.max(0, Math.ceil((new Date(code.expires) - Date.now()) / 1000)));
    tick();
    const t = setInterval(tick, 1000);
    return () => clearInterval(t);
  }, [code]);
  return (
    <section class="panel">
      <h2>{words.connectPhone}</h2>
      <p>{words.connectPhoneHint}</p>
      <Error error={err} />
      {code && left > 0 ? (
        <>
          <QrCode text={pairLink('pair', code.code)} label={words.connectPhone} />
          <p class="small muted">{fill(words.connectPhoneScan, { time: `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}` })}</p>
        </>
      ) : (
        <>
          {code && <p>{words.codeGone}</p>}
          <button onClick={make}><Icon name="screen" />{code ? words.newCode : words.showQr}</button>
        </>
      )}
    </section>
  );
}
