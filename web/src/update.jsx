// A new version of seer: a notice on Home, until you put it away on this
// device, and a line under System. The Android app offers itself there too.
import { useState } from 'preact/hooks';
import { can } from './api.js';
import { useFetch } from './hooks.js';
import { fill, strings } from './strings.js';

const w = strings.update;
const SEEN = 'updateSeen';

// useUpdate gives the release this server can be updated to.
function useUpdate() {
  const { data } = useFetch(can('manage_settings') ? '/update' : null, 3600000);
  return data?.server ? data : null;
}

const WhatsNew = ({ url, button }) => <a class={button ? 'button' : ''} href={url} target="_blank" rel="noreferrer">{w.whatsNew}</a>;

export function UpdateNotice() {
  const update = useUpdate();
  const [seen, setSeen] = useState(localStorage.getItem(SEEN));
  const mark = `server ${update?.version}`;
  if (!update || seen === mark) return null;
  return (
    <section class="update">
      <strong>{fill(w.server, update)}</strong>
      <p class="small muted">{fill(w.serverText, update)}</p>
      <div class="actions">
        <WhatsNew button url={update.url} />
        <button class="plain" onClick={() => { localStorage.setItem(SEEN, mark); setSeen(mark); }}>{w.notNow}</button>
      </div>
    </section>
  );
}

export function UpdateLine() {
  const update = useUpdate();
  return update && <p><strong>{fill(w.server, update)}.</strong> <WhatsNew url={update.url} /></p>;
}
