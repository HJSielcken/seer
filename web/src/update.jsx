// A new release of seer, in a line under System for who can update the server.
// What the page itself does about a new version on the server is in push.jsx.
import { useFetch } from './hooks.js';
import { fill, strings } from './strings.js';

const w = strings.update;

export function UpdateLine() {
  const { data } = useFetch('/update', 3600000);
  return data?.server && <p><strong>{fill(w.server, data)}.</strong> <a href={data.url} target="_blank" rel="noreferrer">{w.whatsNew}</a></p>;
}
