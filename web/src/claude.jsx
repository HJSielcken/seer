// Claude and other apps that can use seer, in Settings under Claude.
import { api } from './api.js';
import { Error, Skeleton } from './components.jsx';
import { ask, toast } from './dialog.jsx';
import { ago } from './format.js';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';

// Address is what someone adds to Claude.
export function Address({ url }) {
  const copy = async () => {
    try { await navigator.clipboard.writeText(url); toast('Address copied.'); } catch { toast('Copying is not allowed here. Select the address instead.', true); }
  };
  return (
    <div class="wide">
      <p>In Claude, open Settings, then Connectors, and add a custom connector with this address. You sign in with your seer account.</p>
      <div class="inline"><code>{url}</code><button type="button" class="small" onClick={copy}>Copy</button></div>
      {!url.startsWith('https://') && <p class="warn small"><Icon name="warn" />claude.ai needs an address that starts with https and works from the internet. Claude Code on your own network can use this one.</p>}
    </div>
  );
}

export function Connections() {
  const { data, error } = useFetch('/mcp/connections');
  const disconnect = async (c) => {
    const ok = await ask({
      title: `Disconnect ${c.client}?`, text: `${c.client} of ${c.user} has to sign in again to use seer.`,
      options: [{ label: 'Disconnect', value: true, kind: 'delete' }],
    });
    if (!ok) return;
    try { await api.del(`/mcp/connections/${c.id}`); toast(`${c.client} disconnected.`); } catch (e) { toast(e.message, true); }
  };
  if (!data) return <div class="wide">{error ? <Error error={error} /> : <Skeleton kind="rows" />}</div>;
  if (!data.length) return <p class="wide muted">Nothing is connected.</p>;
  return (
    <div class="wide rows">
      {data.map((c) => (
        <div class="row-item" key={c.id}>
          <div class="grow"><strong class="wrap">{c.client}</strong><span class="small muted block">{c.user} · connected {ago(c.createdAt)} · last used {ago(c.usedAt)}</span></div>
          <button type="button" aria-label={`Disconnect ${c.client} of ${c.user}`} onClick={() => disconnect(c)}>Disconnect</button>
        </div>
      ))}
    </div>
  );
}
