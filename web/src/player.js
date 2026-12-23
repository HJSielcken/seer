// Plays a file in a <video> while its bytes still come in. Browsers don't play
// from a function, and most not from Matroska either, so the packets inside
// are put in small MP4 parts as they are needed (Media Source Extensions). The
// picture stays as it is. Dolby sound, which browsers don't have, becomes AAC
// with decoders in WebAssembly.
import {
  ALL_FORMATS, AppendOnlyStreamTarget, AudioSampleSink, AudioSampleSource, CustomSource, EncodedAudioPacketSource,
  EncodedPacketSink, EncodedVideoPacketSource, Input, Mp4OutputFormat, Output,
} from 'mediabunny';

const AHEAD = 40; // seconds ready past where it plays
const BEHIND = 15; // seconds kept before it

const Source = window.ManagedMediaSource || window.MediaSource;
const plays = (mime) => !!Source?.isTypeSupported(mime);
const names = { avc: 'H.264', hevc: 'H.265', av1: 'AV1', vp9: 'VP9', vp8: 'VP8' };

export class Player {
  // file: {size, read(start, end)}. onSeek is told before other bytes are read.
  constructor(video, file, { onSeek, onError }) {
    Object.assign(this, { video, file, onSeek, onError });
    this.run = 0;
  }

  async open() {
    this.input = new Input({
      formats: ALL_FORMATS,
      source: new CustomSource({ getSize: () => this.file.size, read: (a, b) => this.file.read(a, b), handleUnhandledError: () => {} }),
    });
    this.picture = await this.input.getPrimaryVideoTrack();
    const codec = await this.picture?.getCodecParameterString();
    if (!codec) throw new Error('This file has no video that a browser knows.');
    this.mime = `video/mp4; codecs="${codec}`;
    if (!plays(`${this.mime}"`)) throw new Error(`This browser can't play ${names[await this.picture.getCodec()] || codec} video. Try another release.`);
    this.pictureConfig = await this.picture.getDecoderConfig();
    this.sounds = [];
    for (const track of await this.input.getAudioTracks()) {
      this.sounds.push({ track, codec: await track.getCodec(), language: await track.getLanguageCode(), name: await track.getName(), main: (await track.getDisposition())?.default });
    }
    this.sound = this.sounds.find((s) => s.codec && s.main) || this.sounds.find((s) => s.codec) || null;
    this.silent = this.sounds.length > 0 && !this.sound;

    this.media = new Source();
    this.video.disableRemotePlayback = true; // ManagedMediaSource asks for it
    this.url = URL.createObjectURL(this.media);
    this.video.src = this.url;
    await new Promise((resolve) => this.media.addEventListener('sourceopen', resolve, { once: true }));
    this.media.duration = await this.picture.getDurationFromMetadata() ?? await this.picture.computeDuration();
    this.seeking = () => { if (!this.buffered(this.video.currentTime)) this.start(this.video.currentTime); };
    this.video.addEventListener('seeking', this.seeking);
    await this.start(0);
  }

  buffered(t) {
    const b = this.video.buffered;
    for (let i = 0; i < b.length; i++) if (t >= b.start(i) - 0.1 && t < b.end(i) - 0.1) return b.end(i);
    return 0;
  }

  // setSound changes the language while it plays.
  setSound(sound) {
    this.sound = sound;
    return this.start(this.video.currentTime, true);
  }

  // start fills the player from a moment on. Another start ends it.
  async start(from, clean = false) {
    const run = ++this.run;
    const over = () => run !== this.run;
    this.onSeek();
    try {
      await this.stopped;
    } catch { /* it told already */ }
    if (over()) return;
    this.stopped = this.fill(from, clean, over).catch((e) => { if (!over() && e?.name !== 'AbortError') this.onError(e); });
  }

  async fill(from, clean, over) {
    // Which sound goes in, and as what.
    let audio = null;
    if (this.sound) {
      const { track, codec } = this.sound;
      const own = await track.getCodecParameterString();
      if (own && plays(`${this.mime}, ${own}"`)) audio = { codec, name: own, sink: new EncodedPacketSink(track), source: new EncodedAudioPacketSource(codec), config: await track.getDecoderConfig() };
      else {
        const coders = [import('@mediabunny/aac-encoder').then((m) => m.registerAacEncoder())];
        if (codec === 'ac3' || codec === 'eac3') coders.push(import('@mediabunny/ac3').then((m) => m.registerAc3Decoder()));
        this.coders ||= Promise.all(coders);
        await this.coders;
        audio = { name: 'mp4a.40.2', sink: new AudioSampleSink(track), source: new AudioSampleSource({ codec: 'aac', bitrate: 192000, transform: { numberOfChannels: 2, sampleRate: 48000 } }) };
      }
    }
    if (over()) return;
    const mime = `${this.mime}${audio ? `, ${audio.name}` : ''}"`;
    if (!this.buffer) this.buffer = this.media.addSourceBuffer(mime);
    else {
      this.buffer.abort();
      this.buffer.changeType(mime);
      if (clean) await this.change(() => this.buffer.remove(0, Infinity));
    }

    const pictures = new EncodedPacketSink(this.picture);
    const first = await pictures.getKeyPacket(from, { verifyKeyPackets: true }) || await pictures.getFirstKeyPacket({ verifyKeyPackets: true });
    if (!first || over()) return;
    const output = new Output({
      format: new Mp4OutputFormat({ fastStart: 'fragmented', minimumFragmentDuration: 0.5 }),
      target: new AppendOnlyStreamTarget(new WritableStream({ write: (chunk) => this.append(chunk, over) })),
    });
    const source = new EncodedVideoPacketSource(await this.picture.getCodec());
    output.addVideoTrack(source);
    if (audio) output.addAudioTrack(audio.source);
    await output.start();

    // Picture and sound take turns, so that neither gets ahead of the other.
    const start = Math.max(0, first.timestamp);
    const picture = pictures.packets(first);
    const sound = !audio ? null : audio.config ? audio.sink.packets(await audio.sink.getPacket(start) || undefined) : audio.sink.samples(start);
    let p = await picture.next();
    let s = sound ? await sound.next() : { done: true };
    let pictureMeta = { decoderConfig: this.pictureConfig }, soundMeta = audio?.config && { decoderConfig: audio.config };
    try {
      while (!over() && !(p.done && s.done)) {
        if (!p.done && (s.done || p.value.timestamp <= s.value.timestamp)) {
          await source.add(p.value, pictureMeta);
          pictureMeta = undefined;
          p = await picture.next();
          if (p.done) source.close();
        } else {
          if (s.value.timestamp >= 0) {
            await audio.source.add(s.value, soundMeta);
            soundMeta = undefined;
          }
          s.value.close?.();
          s = await sound.next();
          if (s.done) audio.source.close();
        }
      }
      if (!over()) {
        await output.finalize();
        if (!over() && this.media.readyState === 'open') this.media.endOfStream();
      }
    } finally {
      if (!s.done) s.value.close?.();
      picture.return();
      sound?.return();
      if (over()) await output.cancel().catch(() => {});
    }
  }

  // change does something to the buffer and waits until it is done.
  change(what) {
    return new Promise((resolve, reject) => {
      const done = () => { this.buffer.removeEventListener('error', failed); resolve(); };
      const failed = () => { this.buffer.removeEventListener('updateend', done); reject(this.video.error || new Error('The browser could not play this part.')); };
      this.buffer.addEventListener('updateend', done, { once: true });
      this.buffer.addEventListener('error', failed, { once: true });
      try { what(); } catch (e) {
        this.buffer.removeEventListener('updateend', done);
        this.buffer.removeEventListener('error', failed);
        reject(e);
      }
    });
  }

  async append(chunk, over) {
    const wait = () => new Promise((resolve) => setTimeout(resolve, 200));
    while (!over() && this.buffered(this.video.currentTime) - this.video.currentTime > AHEAD) await wait();
    while (!over()) {
      const before = this.video.currentTime - BEHIND;
      if (this.video.buffered.length && this.video.buffered.start(0) < before - 10) await this.change(() => this.buffer.remove(0, before));
      try {
        await this.change(() => this.buffer.appendBuffer(chunk));
        return;
      } catch (e) {
        if (e.name !== 'QuotaExceededError') throw e;
        await wait(); // full: go on when some of it has played
      }
    }
  }

  close() {
    this.run++;
    this.video.removeEventListener('seeking', this.seeking);
    this.input?.dispose();
    this.video.removeAttribute('src');
    this.video.load();
    URL.revokeObjectURL(this.url);
  }
}
