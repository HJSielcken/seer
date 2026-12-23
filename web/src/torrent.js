// A BitTorrent client that runs in the page. A browser can't connect to peers
// itself, so the bytes go through seer (internal/relay), over fetch. All the
// rest is here: the talk with the peers, which pieces to get first, and the
// check that each piece is right. Pieces are only kept in memory, around the
// part that plays, and nothing is uploaded to other peers.

const BLOCK = 16384; // what peers send at a time
const KEEP = 192 << 20; // bytes of pieces in memory
const AHEAD = 64 << 20; // how far to download past what was read last
const MAX_PEERS = 40;

const text = new TextDecoder();
const latin = new TextDecoder('latin1');
const encode = (s) => new TextEncoder().encode(s);

export function concat(...parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) { out.set(p, at); at += p.length; }
  return out;
}

const u32 = (...values) => {
  const out = new DataView(new ArrayBuffer(values.length * 4));
  values.forEach((v, i) => out.setUint32(i * 4, v));
  return new Uint8Array(out.buffer);
};
const readU32 = (b, at = 0) => ((b[at] << 24) | (b[at + 1] << 16) | (b[at + 2] << 8) | b[at + 3]) >>> 0;

// decode reads one bencoded value. Strings stay bytes. end is where it stops.
export function decode(b, at = 0) {
  const until = (c) => { const i = b.indexOf(c, at); if (i < 0) throw new Error('cut off'); return i; };
  const c = b[at];
  if (c === 0x69) { // i
    const end = until(0x65);
    return { value: Number(latin.decode(b.subarray(at + 1, end))), end: end + 1 };
  }
  if (c === 0x6c || c === 0x64) { // l, d
    const items = [];
    at++;
    while (b[at] !== 0x65) {
      if (at >= b.length) throw new Error('cut off');
      const item = decode(b, at);
      items.push(item.value);
      at = item.end;
    }
    if (c === 0x6c) return { value: items, end: at + 1 };
    const value = Object.create(null);
    for (let i = 0; i + 1 < items.length; i += 2) value[latin.decode(items[i])] = items[i + 1];
    return { value, end: at + 1 };
  }
  const colon = until(0x3a);
  const n = Number(latin.decode(b.subarray(at, colon)));
  if (!(n >= 0) || colon + 1 + n > b.length) throw new Error('not bencoded');
  return { value: b.subarray(colon + 1, colon + 1 + n), end: colon + 1 + n };
}

const hex = (b) => Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
const sha1 = async (b) => new Uint8Array(await crypto.subtle.digest('SHA-1', b));

// Link is the way to the peers: one answer that keeps coming, and small
// requests. Both have the frames that internal/relay describes.
class Link {
  constructor(id, onFrame, onEnd) {
    this.url = `/api/stream/${id}`;
    this.stop = new AbortController();
    this.outbox = [];
    this.read(onFrame).then(() => onEnd(new Error('The connection with seer ended.')), (e) => { if (!this.stop.signal.aborted) onEnd(e); });
    this.onEnd = onEnd;
  }

  async read(onFrame) {
    const res = await fetch(this.url, { signal: this.stop.signal });
    if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || res.statusText);
    const reader = res.body.getReader();
    let parts = [], size = 0, need = 9;
    for (;;) {
      const { value, done } = await reader.read();
      if (done) return;
      parts.push(value);
      size += value.length;
      if (size < need) continue;
      const b = parts.length > 1 ? concat(...parts) : value;
      let at = 0;
      need = 9;
      while (b.length - at >= 9) {
        const n = readU32(b, at + 5);
        if (b.length - at < 9 + n) { need = 9 + n; break; }
        onFrame(readU32(b, at), String.fromCharCode(b[at + 4]), b.subarray(at + 9, at + 9 + n));
        at += 9 + n;
      }
      parts = at < b.length ? [b.slice(at)] : [];
      size = b.length - at;
    }
  }

  send(peer, kind, data = new Uint8Array()) {
    // Messages to the same peer go along in one frame.
    const last = this.outbox.at(-1);
    if (kind === 'd' && last?.kind === 'd' && last.peer === peer) last.data.push(data);
    else this.outbox.push({ peer, kind, data: [data] });
    if (!this.sending) this.sending = this.flush();
  }

  // One request at a time keeps the frames in order. What comes in between
  // goes along with the next.
  async flush() {
    await null;
    try {
      while (this.outbox.length && !this.stop.signal.aborted) {
        const body = concat(...this.outbox.flatMap(({ peer, kind, data }) => {
          const size = data.reduce((n, d) => n + d.length, 0);
          return [u32(peer), new Uint8Array([kind.charCodeAt(0)]), u32(size), ...data];
        }));
        this.outbox = [];
        const res = await fetch(this.url, { method: 'POST', body, signal: this.stop.signal });
        if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || res.statusText);
      }
    } catch (e) {
      if (!this.stop.signal.aborted) this.onEnd(e);
    }
    this.sending = null;
  }

  close() { this.stop.abort(); }
}

class Peer {
  constructor(torrent, id, address) {
    Object.assign(this, { torrent, id, address });
    this.open = false;
    this.choked = true;
    this.have = new Set(); // until the number of pieces is known
    this.bits = null;
    this.all = false;
    this.pending = new Map(); // "piece:begin" → when it was asked
    this.parts = [];
    this.size = 0;
    this.need = 4;
    this.since = performance.now();
    this.heard = this.since;
    this.rate = 0; // bytes per second, smoothed
    this.count = 0;
    this.strikes = 0;
  }

  has(piece) { return this.all || this.have.has(piece) || !!(this.bits && this.bits[piece >> 3] & (128 >> (piece & 7))); }

  say(type, ...data) {
    const body = concat(...data);
    this.torrent.link.send(this.id, 'd', concat(u32(body.length + 1), new Uint8Array([type]), body));
  }

  opened(reserved) {
    this.open = true;
    this.heard = performance.now();
    if (reserved[5] & 0x10) this.say(20, new Uint8Array([0]), encode('d1:md11:ut_metadatai1e6:ut_pexi2eee'));
    this.say(2); // interested
  }

  data(chunk) {
    this.heard = performance.now();
    this.parts.push(chunk);
    this.size += chunk.length;
    if (this.size < this.need) return;
    const b = this.parts.length > 1 ? concat(...this.parts) : chunk;
    let at = 0;
    this.need = 4;
    while (b.length - at >= 4) {
      const n = readU32(b, at);
      if (n > 2 << 20) { this.torrent.drop(this); return; }
      if (b.length - at < 4 + n) { this.need = 4 + n; break; }
      if (n) this.message(b[at + 4], b.subarray(at + 5, at + 4 + n));
      at += 4 + n;
    }
    this.parts = at < b.length ? [b.slice(at)] : [];
    this.size = b.length - at;
  }

  message(type, b) {
    if (type === 0) { this.choked = true; this.torrent.release(this); }
    else if (type === 1) { this.choked = false; this.torrent.ask(this); }
    else if (type === 4) { this.have.add(readU32(b)); this.torrent.ask(this); }
    else if (type === 5) { this.bits = b.slice(); this.torrent.ask(this); }
    else if (type === 7) this.torrent.block(this, readU32(b), readU32(b, 4), b.subarray(8));
    else if (type === 20) { try { this.extended(b[0], b.subarray(1)); } catch { /* not worth losing it over */ } }
  }

  extended(id, b) {
    const { value, end } = decode(b);
    if (id === 0) {
      const m = value.m?.ut_metadata, size = value.metadata_size;
      if (!m || !(size > 0 && size < 32 << 20) || this.torrent.info) return;
      this.meta = { size, parts: [] };
      for (let i = 0; i * BLOCK < size; i++) this.say(20, new Uint8Array([m]), encode(`d8:msg_typei0e5:piecei${i}ee`));
    } else if (id === 1 && value.msg_type === 1 && this.meta) {
      this.meta.parts[value.piece] = b.slice(end);
      const got = this.meta.parts.reduce((n, p) => n + p.length, 0);
      if (got >= this.meta.size) { this.torrent.metadata(concat(...this.meta.parts)); this.meta = null; }
    } else if (id === 2 && value.added) {
      const out = [];
      for (let i = 0; i + 6 <= value.added.length && i < 300; i += 6) {
        const a = value.added.subarray(i, i + 6);
        out.push(`${a[0]}.${a[1]}.${a[2]}.${a[3]}:${(a[4] << 8) | a[5]}`);
      }
      this.torrent.found(out);
    }
  }
}

export class Torrent {
  // onReady comes with the list of files, onEnd when it can't go on.
  constructor({ id, infoHash }, { onReady, onEnd }) {
    Object.assign(this, { infoHash, onReady, onEnd });
    this.peers = new Map();
    this.known = new Set();
    this.queue = []; // addresses to try
    this.next = 1;
    this.pieces = new Map(); // piece → {data, got, blocks} while it comes in, {data, done} after
    this.waiting = []; // reads that need pieces, the latest last
    this.last = 0; // the piece that was read last
    this.received = 0;
    this.speed = 0;
    this.link = new Link(id, (peer, kind, data) => this.frame(peer, kind, data), (e) => { this.close(); onEnd(e); });
    this.timer = setInterval(() => this.tick(), 500);
  }

  frame(id, kind, data) {
    if (kind === 'p') { this.found(JSON.parse(text.decode(data))); return; }
    const peer = this.peers.get(id);
    if (!peer) return;
    if (kind === 'o') peer.opened(data);
    else if (kind === 'd') peer.data(data);
    else if (kind === 'x') {
      this.release(peer);
      this.peers.delete(id);
      // One that worked may do so again. The others had their chance.
      const { address } = peer;
      if (peer.open) setTimeout(() => { if (!this.closed && this.queue.length < 100) { this.queue.push(address); this.connect(); } }, 5000);
      this.connect();
    }
  }

  found(addresses) {
    for (const a of addresses) if (!this.known.has(a)) { this.known.add(a); this.queue.push(a); }
    this.connect();
  }

  connect() {
    while (this.peers.size < MAX_PEERS && this.queue.length) {
      const peer = new Peer(this, this.next++, this.queue.shift());
      this.peers.set(peer.id, peer);
      this.link.send(peer.id, 'c', encode(peer.address));
    }
  }

  drop(peer) {
    if (!this.peers.delete(peer.id)) return;
    this.release(peer);
    this.link.send(peer.id, 'x');
    this.connect();
  }

  get connected() { return [...this.peers.values()].filter((p) => p.open).length; }

  async metadata(b) {
    if (this.info || hex(await sha1(b)) !== this.infoHash || this.info) return;
    const info = decode(b).value;
    if (!info.pieces) { this.close(); this.onEnd(new Error('This torrent is of a newer kind (v2), which this can\'t read.')); return; }
    this.info = info;
    this.pieceLength = info['piece length'];
    this.hashes = info.pieces;
    let offset = 0;
    const name = text.decode(info['name.utf-8'] || info.name);
    this.files = (info.files || [{ length: info.length, path: [info.name] }]).map((f) => {
      const file = { name: (f['path.utf-8'] || f.path).map((p) => text.decode(p)).join('/') || name, size: f.length, offset };
      offset += f.length;
      return file;
    });
    this.size = offset;
    this.onReady(this.files);
  }

  lengthOf(piece) { return Math.min(this.pieceLength, this.size - piece * this.pieceLength); }

  // read gives bytes of a file, as soon as their pieces are there.
  async read(file, start, end) {
    const from = file.offset + start, to = file.offset + end;
    const first = Math.floor(from / this.pieceLength), last = Math.floor((to - 1) / this.pieceLength);
    const out = new Uint8Array(end - start);
    for (let piece = first; piece <= last; piece++) {
      const data = await this.piece(piece);
      const base = piece * this.pieceLength;
      const a = Math.max(from, base), z = Math.min(to, base + data.length);
      out.set(data.subarray(a - base, z - base), a - from);
    }
    return out;
  }

  piece(index) {
    // The next pieces follow this one. The end of the file and its index are
    // read once in between, and the reading after that sets it right again.
    this.last = index;
    const have = this.pieces.get(index);
    if (have?.done) { have.used = performance.now(); return have.data; }
    return new Promise((resolve, reject) => {
      this.waiting.push({ index, resolve, reject });
      if (this.moved) this.cancel();
      this.askAll();
    });
  }

  // forget is for when another part is going to be read: nobody waits for the
  // reads of before any more.
  forget() {
    this.moved = true;
    this.waiting.forEach((w) => w.reject(new DOMException('moved on', 'AbortError')));
    this.waiting = [];
  }

  // cancel takes back what peers were asked for and still have to send, but
  // that isn't near the new part. It would come first otherwise.
  cancel() {
    this.moved = false;
    const next = new Set(this.wanted());
    for (const peer of this.peers.values()) {
      for (const key of [...peer.pending.keys()]) {
        const [index, begin] = key.split(':').map(Number);
        if (next.has(index)) continue;
        const p = this.pieces.get(index);
        if (p?.blocks) p.blocks[begin / BLOCK].asked = 0;
        peer.pending.delete(key);
        peer.say(8, u32(index, begin, Math.min(BLOCK, this.lengthOf(index) - begin)));
      }
    }
  }

  // wanted are the pieces to get, the most urgent first.
  * wanted() {
    for (let i = this.waiting.length - 1; i >= 0; i--) yield this.waiting[i].index;
    const until = Math.min(this.last + Math.ceil(AHEAD / this.pieceLength), Math.ceil(this.size / this.pieceLength) - 1);
    for (let i = this.last; i <= until; i++) yield i;
  }

  askAll() { for (const p of [...this.peers.values()].sort((a, b) => b.rate - a.rate)) this.ask(p); }

  // ask fills the line of requests at a peer, with about two seconds of work.
  ask(peer) {
    if (!this.info || !peer.open || peer.choked || (!this.waiting.length && !this.pieces.size)) return;
    let room = Math.min(200, Math.max(8, Math.ceil(peer.rate * 2 / BLOCK))) - peer.pending.size;
    if (room <= 0) return;
    const now = performance.now();
    const urgent = new Set(this.waiting.map((w) => w.index));
    for (const index of this.wanted()) {
      if (!peer.has(index)) continue;
      let p = this.pieces.get(index);
      if (p?.done || p?.checking) continue;
      if (!p) {
        const size = this.lengthOf(index);
        p = { data: new Uint8Array(size), got: 0, blocks: Array.from({ length: Math.ceil(size / BLOCK) }, () => ({ asked: 0, done: false })), from: new Set() };
        this.pieces.set(index, p);
      }
      for (let i = 0; i < p.blocks.length; i++) {
        const block = p.blocks[i], key = `${index}:${i * BLOCK}`;
        // What the player waits for is asked of a second peer when the first
        // one takes long.
        if (block.done || peer.pending.has(key) || (block.asked && !(urgent.has(index) && now - block.asked > 3000))) continue;
        block.asked = now;
        peer.pending.set(key, now);
        peer.say(6, u32(index, i * BLOCK, Math.min(BLOCK, p.data.length - i * BLOCK)));
        if (--room <= 0) return;
      }
    }
  }

  // release gives back what a peer was asked for, so others can be asked.
  release(peer) {
    for (const key of peer.pending.keys()) {
      const [index, begin] = key.split(':').map(Number);
      const block = this.pieces.get(index)?.blocks?.[begin / BLOCK];
      if (block) block.asked = 0;
    }
    peer.pending.clear();
  }

  block(peer, index, begin, data) {
    peer.pending.delete(`${index}:${begin}`);
    peer.count += data.length;
    this.received += data.length;
    const p = this.pieces.get(index);
    const block = p?.blocks?.[begin / BLOCK];
    if (block && !block.done && data.length === Math.min(BLOCK, p.data.length - begin)) {
      block.done = true;
      p.data.set(data, begin);
      p.got += data.length;
      p.from.add(peer);
      if (p.got === p.data.length) this.check(index, p);
    }
    this.ask(peer);
  }

  async check(index, p) {
    p.checking = true;
    const sum = await sha1(p.data);
    if (this.pieces.get(index) !== p) return;
    if (sum.some((x, i) => x !== this.hashes[index * 20 + i])) {
      this.pieces.delete(index);
      for (const peer of p.from) if (++peer.strikes >= (p.from.size > 1 ? 3 : 1)) this.drop(peer);
      this.askAll();
      return;
    }
    this.pieces.set(index, { data: p.data, done: true, used: performance.now() });
    this.waiting = this.waiting.filter((w) => { if (w.index === index) w.resolve(p.data); return w.index !== index; });
    this.tidy();
  }

  // tidy lets go of the pieces that were used longest ago, and never of those
  // that come next.
  tidy() {
    const most = Math.max(4, Math.floor(KEEP / this.pieceLength));
    if (this.pieces.size <= most) return;
    const next = new Set(this.wanted());
    const old = [...this.pieces].filter(([i]) => !next.has(i)).sort((a, b) => (a[1].used || 0) - (b[1].used || 0));
    for (const [i] of old.slice(0, this.pieces.size - most)) this.pieces.delete(i);
  }

  tick() {
    const now = performance.now();
    let sum = 0;
    for (const p of [...this.peers.values()]) {
      p.rate = p.rate * 0.7 + p.count * 2 * 0.3;
      p.count = 0;
      sum += p.rate;
      if (!p.open) continue; // seer gives up on it by itself
      if (now - (p.said || p.since) > 90000) { p.said = now; this.link.send(p.id, 'd', u32(0)); }
      // One that takes requests and sends nothing, or that lets nobody in
      // while others are waiting for a place.
      const oldest = p.pending.values().next().value;
      if ((oldest && now - oldest > 15000 && now - p.heard > 10000) || (this.info && p.choked && this.queue.length && now - p.since > 40000)) this.drop(p);
    }
    this.speed = sum;
    this.askAll();
  }

  close() {
    this.closed = true;
    clearInterval(this.timer);
    this.forget();
    this.link.close();
    this.peers.clear();
    this.pieces.clear();
  }
}
