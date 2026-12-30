// The sign-in page on a computer and a TV: the phone on the left, and a password or a
// code in Jellyfin on the right. A computer begins with the password. A TV begins with
// the code, as nobody likes to type with a remote.
import { useState } from 'preact/hooks';
import { Spinner } from './components.jsx';
import { PasswordForm, SignInCode, useQuickConnect } from './signin.jsx';
import { strings } from './strings.js';
import { desktop } from './desktop.js';
import { onTV, otherAddress } from './webos.js';

const words = strings.signIn;

export const isWide = () => onTV || matchMedia('(min-width: 900px)').matches;

export function WideLogin({ onDone, jellyfin }) {
  const quick = useQuickConnect(jellyfin);
  const [typing, setTyping] = useState(!onTV);
  const password = quick === false || typing;
  // On a TV the focus goes to where the other way in begins.
  const swap = () => { if (onTV) document.activeElement?.blur(); setTyping(!typing); };
  return (
    <div class="login">
      <div class="login-box wide">
        <header><h1 class="logo">seer</h1><p>{jellyfin ? words.withJellyfin : words.title}</p></header>
        <div class="login-ways">
          <section><h2>{words.byPhone}</h2><SignInCode way="phone" onDone={onDone} size={onTV ? 300 : 200} /></section>
          <section>
            <h2>{password ? words.byPassword : words.quickConnect}</h2>
            {password ? <PasswordForm onDone={onDone} start={!onTV} /> : quick === null ? <Spinner /> : <SignInCode way="code" onDone={onDone} />}
          </section>
        </div>
        <footer>
          <span class="muted">{location.host}</span>
          {quick && <button type="button" onClick={swap}>{typing ? words.useQuickConnect : words.usePassword}</button>}
          {(onTV || desktop) && <button type="button" onClick={otherAddress}>{words.otherAddress}</button>}
        </footer>
      </div>
    </div>
  );
}
