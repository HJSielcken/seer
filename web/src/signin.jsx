// The sign-in page, and signing in a phone or a browser without a password.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { Error, Spinner } from './components.jsx';
import { Icon } from './icons.jsx';
import { QrCode } from './qr.jsx';
import { fill, strings } from './strings.js';

const words = strings.signIn;

// A QR holds a page of this server, so the camera of the phone can open it too:
// open.html hands it on to the app.
const pairLink = (kind, value) => `${new URL('./open.html', location.href.split('#')[0]).href}?${kind}=${value}`;

// PasswordForm is the ordinary way in.
export function PasswordForm({ onDone, start = true, children }) {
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
    <form onSubmit={submit}>
      <label class="field"><span class="field-label">{words.user}</span><input value={user} autocomplete="username" autofocus={start} onInput={(e) => setUser(e.currentTarget.value)} /></label>
      <label class="field"><span class="field-label">{words.password}</span><input type="password" value={pass} autocomplete="current-password" onInput={(e) => setPass(e.currentTarget.value)} /></label>
      <Error error={err} />
      <button class="primary" disabled={busy || !user}>{busy ? words.busy : words.submit}</button>
      {children}
    </form>
  );
}

export function Login({ onDone, jellyfin }) {
  return (
    <div class="login">
      <div class="login-box">
        <h1 class="logo">seer</h1>
        <p>{jellyfin ? words.withJellyfin : words.title}</p>
        <PasswordForm onDone={onDone}><OtherWays jellyfin={jellyfin} onDone={onDone} /></PasswordForm>
      </div>
    </div>
  );
}

// useQuickConnect tells whether Quick Connect is on in Jellyfin; null while asking.
export function useQuickConnect(jellyfin) {
  const [on, setOn] = useState(jellyfin ? null : false);
  useEffect(() => { if (jellyfin) api.get('/auth/quickconnect').then((a) => setOn(a.enabled), () => setOn(false)); }, [jellyfin]);
  return on;
}

// SignInCode shows a QR code for the app on a phone (way is phone), or a code to
// enter in Jellyfin (way is code), and waits until it is used.
export function SignInCode({ way, onDone, size }) {
  const [shown, setShown] = useState(null);
  const [gone, setGone] = useState(false);
  const [err, setErr] = useState(null);
  const start = async () => {
    setShown(null);
    setGone(false);
    setErr(null);
    try { setShown(await api.post(way === 'phone' ? '/auth/offer' : '/auth/quickconnect')); } catch (e) { setErr(e); }
  };
  useEffect(() => { start(); }, []);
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
  const renew = <button type="button" class="link" onClick={start}>{words.newCode}</button>;
  if (err) return <><Error error={err} /><p>{renew}</p></>;
  if (gone) return <p>{words.codeGone} {renew}</p>;
  if (!shown) return <Spinner />;
  return way === 'phone' ? <><QrCode text={pairLink('approve', shown.id)} label={words.withPhone} size={size} /><p class="small">{words.withPhoneHint}</p></>
    : <><strong class="sign-in-code">{shown.code}</strong><p class="small">{words.codeHint}</p></>;
}

// OtherWays are the ways in without a password.
function OtherWays({ jellyfin, onDone }) {
  const quick = useQuickConnect(jellyfin);
  const [way, setWay] = useState('');
  const [turn, setTurn] = useState(0); // the same button again gives a new code
  const start = (w) => { setWay(w); setTurn((n) => n + 1); };
  return (
    <div class="other-ways">
      <span class="muted small">{words.orWithout}</span>
      <div class="actions">
        <button type="button" class="small" aria-pressed={way === 'phone'} onClick={() => start('phone')}>{words.withPhone}</button>
        {quick && <button type="button" class="small" aria-pressed={way === 'code'} onClick={() => start('code')}>{words.withCode}</button>}
      </div>
      {way && <SignInCode key={turn} way={way} onDone={onDone} />}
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
          <button onClick={make}><Icon name="screen" size={16} />{code ? words.newCode : words.showQr}</button>
        </>
      )}
    </section>
  );
}
