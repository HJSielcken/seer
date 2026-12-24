// File details: what is in a video file, as Jellyfin read it.
import { bytes } from './api.js';
import { useFetch } from './hooks.js';
import { Error, Facts, Spinner } from './components.jsx';
import { Modal } from './dialog.jsx';
import { bitRate, dateTime, languageName, playTime } from './format.js';

const language = (code) => (!code || code === 'und' ? 'Unknown language' : languageName(code));

// Tracks lists the sound or subtitles: the language, and what it is under it.
const Tracks = ({ title, none, list, line }) => (
  <>
    <h3>{title}</h3>
    {!list.length && <p class="muted">{none}</p>}
    <ul class="tracks">
      {list.map((t, i) => (
        <li key={i}><strong>{language(t.language)}{t.title && <span class="muted"> {t.title}</span>}</strong>
          <span class="small">{line(t).filter(Boolean).join(', ')}</span></li>
      ))}
    </ul>
  </>
);

export function FileDetails({ file, title, onClose }) {
  const { data: d, error } = useFetch(`/files/${file.id}/details`, 0, { fresh: true });
  return (
    <Modal title="File details" about={title} class="picker file-details" onClose={onClose}>
      <Error error={error} />
      <div class="picker-list">
        {!d && !error && <Spinner />}
        {d && (
          <>
            {d.problem && <p>{d.problem}</p>}
            {d.video.map((v, i) => (
              <section key={i}>
                <h3>Video</h3>
                <Facts rows={[
                  ['Codec', [v.codec, v.profile].filter(Boolean).join(' ')],
                  ['Picture size', v.width > 0 ? `${v.width} × ${v.height}` : ''],
                  ['Colours', [v.range, v.bitDepth > 0 && `${v.bitDepth}-bit`].filter(Boolean).join(', ')],
                  ['Frame rate', v.frameRate > 0 ? `${+v.frameRate.toFixed(3)} per second` : ''],
                  ['Bit rate', bitRate(v.bitRate)],
                ]} />
              </section>
            ))}
            {!d.problem && (
              <>
                <Tracks title="Sound" none="No sound" list={d.audio}
                  line={(a) => [a.codec, a.channels, bitRate(a.bitRate), a.default && 'default']} />
                <Tracks title="Subtitles" none="No subtitles" list={d.subtitles}
                  line={(s) => [`${s.codec}${s.picture ? ' (pictures)' : ''}`, s.forced && 'forced', s.hi && 'for the hearing-impaired', s.external && 'separate file', s.default && 'default']} />
              </>
            )}
            <h3>File</h3>
            <Facts rows={[
              ['Container', d.container.split(',')[0].toUpperCase()],
              ['Size', bytes(d.size)],
              ['Length', playTime(d.duration)],
              ['Total bit rate', bitRate(d.bitRate)],
              ['Added', dateTime(d.addedAt)],
              ['Release', d.release, true],
              ['Location', d.path, true],
            ]} />
          </>
        )}
      </div>
    </Modal>
  );
}
