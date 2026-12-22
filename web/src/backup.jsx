// Backup and restore, in Settings under General.
import { useRef, useState } from 'preact/hooks';
import { ask, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { bytes } from './api.js';

const wait = (ms) => new Promise((r) => setTimeout(r, ms));

// restarted resolves once seer answers again after its restart.
async function restarted() {
  for (let i = 0; i < 60; i++) {
    await wait(2000);
    if (await fetch('/api/health').then((r) => r.ok, () => false)) return true;
  }
  return false;
}

export function Backup() {
  const input = useRef();
  const [busy, setBusy] = useState('');
  const restore = async (file) => {
    const ok = file && await ask({
      title: 'Restore this backup?',
      text: `Everything in seer now is replaced by what is in ${file.name} (${bytes(file.size)}): settings, library, requests, users and history. Your media files are not touched. seer restarts, and everyone has to sign in again.`,
      options: [{ label: 'Replace everything', value: true, kind: 'danger' }],
    });
    if (!ok) return;
    setBusy('Checking the backup…');
    try {
      const res = await fetch('/api/backup/restore', { method: 'POST', headers: { 'Content-Type': 'application/zip' }, body: file });
      if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || res.statusText);
      setBusy('Restarting…');
      if (!await restarted()) throw new Error('seer did not come back. Look at its log.');
      location.reload();
    } catch (e) { toast(e.message, true); setBusy(''); }
  };
  return (
    <div class="wide">
      <p>A backup has everything seer knows: settings, library, requests, users and history, but no media files. It also holds your passwords and API keys, readable for anyone who has the file, so keep it somewhere safe.</p>
      <div class="actions">
        <a class="button" href="/api/backup" download><Icon name="activity" size={16} />Download a backup</a>
        <button type="button" disabled={!!busy} onClick={() => input.current.click()}><Icon name="refresh" size={16} />{busy || 'Restore a backup'}</button>
        <input ref={input} type="file" accept=".zip,application/zip" hidden aria-label="Backup file"
          onChange={(e) => { const f = e.currentTarget.files[0]; e.currentTarget.value = ''; restore(f); }} />
      </div>
    </div>
  );
}
