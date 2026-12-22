// Withdrawing requests: on the Requests page, and on the page of a title you
// asked for yourself.
import { api, can, session } from './api.js';
import { useFetch } from './hooks.js';
import { ask, toast } from './dialog.jsx';
import { monitorName } from './monitor.jsx';
import { plural } from './format.js';

export const seasonNames = (list) => `season${list.length > 1 ? 's' : ''} ${list.join(', ')}`;
// requestPart names what of a series a request is about, or ''.
export const requestPart = (r) => (r.seasons?.length ? seasonNames(r.seasons) : r.monitor ? monitorName(r.monitor) : '');

// Your own requests, and everyone's for who manages them. Once everything is
// there, there is nothing left to stop, except for new episodes.
export const canWithdraw = (r) => (can('manage_requests') || r.userId === session.user?.id)
  && (r.status === 'pending' || (r.status === 'approved' && !!r.media
    && (r.media.status !== 'available' || (r.media.monitored && !!r.monitor && r.monitor !== 'first'))));

// withdraw asks first, telling what it does. It resolves once that is done.
export async function withdraw(r) {
  try {
    const plan = await api.get(`/requests/${r.id}/withdraw`);
    const title = r.media?.title || 'this item';
    const what = plan.seasons.length ? `${seasonNames(plan.seasons)} of ${title}` : title;
    const text = [
      r.status === 'approved' && plan.stops && `seer stops looking for ${what}.${plan.seasons.length ? ' Episodes you already have stay.' : ''}`,
      plan.others.length > 0 && `${plan.others.join(' and ')} also requested ${plan.stops ? 'part of this' : 'this'}, so seer keeps looking for ${plan.stops ? 'that part' : 'it'}.`,
      plan.downloads > 0 && `${plural(plan.downloads, 'download is', 'downloads are')} still running for it.`,
    ].filter(Boolean).join(' ');
    const v = await ask({
      title: `Withdraw the request for ${title}?`, text,
      options: plan.downloads ? [{ label: 'Withdraw and remove the download', value: 'delete', kind: 'danger' }, { label: 'Withdraw, keep downloading', value: 'keep' }]
        : [{ label: 'Withdraw', value: 'keep', kind: 'danger' }],
    });
    if (!v) return;
    await api.post(`/requests/${r.id}/withdraw${v === 'delete' ? '?deleteDownloads=1' : ''}`);
    toast(`The request for ${title} is withdrawn.`);
  } catch (e) { toast(e.message, true); }
}

// useMyRequests are your own requests for a title that you can withdraw.
export function useMyRequests(type, tmdbId) {
  const { data, reload } = useFetch(can('request') ? `/requests?user=${encodeURIComponent(session.user.id)}` : null, 15000);
  return [(data || []).filter((r) => r.media?.type === type && r.media.tmdbId === Number(tmdbId) && canWithdraw(r)), reload];
}

export function WithdrawButtons({ requests, onDone }) {
  return requests.map((r) => (
    <button key={r.id} class="danger" onClick={async () => { await withdraw(r); onDone(); }}>
      Withdraw request{requests.length > 1 && requestPart(r) ? ` for ${requestPart(r)}` : ''}
    </button>
  ));
}
