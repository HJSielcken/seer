// Doing something to downloads: they say so ("Pausing…") until the page shows
// what came of it.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { toast } from './dialog.jsx';
import { plural } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.downloads;
const doing = new Map(); // the words by the id of a download
const listeners = new Set();
const changed = () => listeners.forEach((f) => f());

// useDoing gives a function that says what these downloads are doing; nothing
// as long as one has nothing to wait for.
export function useDoing() {
  const [, redraw] = useState(0);
  useEffect(() => {
    const on = () => redraw((n) => n + 1);
    listeners.add(on);
    return () => listeners.delete(on);
  }, []);
  return (...items) => {
    const words = new Set(items.map((d) => doing.get(d.id)));
    return words.size === 1 ? [...words][0] : undefined;
  };
}

// act does work to the downloads with these ids. They say words until reload
// has what came of it.
export async function act(ids, words, reload, work) {
  if (ids.some((id) => doing.has(id))) return;
  ids.forEach((id) => doing.set(id, words));
  changed();
  try {
    await work();
    await reload();
  } catch (e) { toast(e.message, true); }
  ids.forEach((id) => doing.delete(id));
  changed();
}

// pauseDownloads pauses or resumes many in one go, without ids all of them,
// and tells how that went.
export async function pauseDownloads(resume, ids = []) {
  const { changed: n } = await api.post(`/downloads/${resume ? 'resume' : 'pause'}`, { ids });
  toast(n ? fill(resume ? w.resumedN : w.pausedN, { downloads: plural(n, 'download') }) : w.noPaused);
}

export function pauseMany(list, resume, reload) {
  const ids = list.map((d) => d.id).filter((id) => !doing.has(id));
  if (ids.length) act(ids, resume ? w.resuming : w.pausing, reload, () => pauseDownloads(resume, ids));
}
