// The files of a title on its page, in the folders that they are in. What you
// can do with a file or a folder is in its menu; a long press selects it, and
// then what you select moves or goes together.
import { createContext } from 'preact';
import { useContext, useEffect, useState } from 'preact/hooks';
import { bytes } from './api.js';
import { asRows, fileTree } from './file-tree.js';
import { epCode, plural } from './format.js';
import { SectionToggle } from './components.jsx';
import { Icon } from './icons.jsx';
import { ItemMenu, Menu } from './menu.jsx';
import { pressable } from './press.js';
import { fill, strings } from './strings.js';
import { AddOwn, Subtitles } from './subtitle.jsx';

const w = strings.files;
const List = createContext();

const fileName = (f) => f.path.split('/').at(-1);
const shortName = (f) => f.episodes.map((e) => epCode(e.season, e.episode)).join(strings.common.and) || fileName(f);
const summary = (files) => fill(w.whatIsIn, { files: plural(files.length, 'file'), size: bytes(files.reduce((n, f) => n + f.size, 0)) || '0 B' });

// subtitlesOf gives, for each file, a menu item with what you can do with its
// subtitles. open({f, what: manage, search or add}) shows SubtitleDialog. With
// more versions of a movie or an episode, the size tells them apart.
export const subtitlesOf = (files, open) => files.map((f) => ({ label: strings.subtitles.title, icon: 'subtitle', hint: files.length > 1 ? bytes(f.size) : undefined, items: [
  { label: strings.subtitles.manage, icon: 'subtitle', run: () => open({ f, what: 'manage' }) },
  { label: strings.subtitles.search, icon: 'search', run: () => open({ f, what: 'search' }) },
  { label: strings.subtitles.addOwn, icon: 'plus', run: () => open({ f, what: 'add' }) },
] }));

export function SubtitleDialog({ f, what, wanted, canFind, onClose, reload }) {
  if (what === 'add') return <AddOwn f={f} wanted={wanted} onDone={reload} onClose={onClose} />;
  return <Subtitles f={f} wanted={wanted} canFind={canFind} onClose={onClose} reload={reload}
    find={what === 'search' ? wanted.find((l) => !isThere(f, l)) || wanted[0] || 'en' : undefined} />;
}

const isThere = (f, l) => !!f.subtitles?.[l] && f.subtitles[l] !== 'missing';

// TitleFiles shows files under the folder that they share. found is what seer
// sees on the disk, once that is known. onAct(what, files, done) moves or
// deletes; done is for when that happened.
export function TitleFiles({ files, found, wanted, manage, onDetails, onSubtitles, onAct }) {
  const [picked, setPicked] = useState(null); // ids, while selecting
  const [menu, setMenu] = useState(null); // {at, name, items} of a right click
  const shared = fileTree(files);
  const tree = asRows(shared);
  const alone = tree !== shared; // the one folder has the menu
  const gone = new Set((found?.files || []).filter((f) => f.missing).map((f) => f.id));
  const chosen = picked ? files.filter((f) => picked.includes(f.id)) : [];

  const toggle = (list) => {
    const now = picked || [];
    setPicked(list.every((f) => now.includes(f.id)) ? now.filter((id) => !list.some((f) => f.id === id)) : [...new Set([...now, ...list.map((f) => f.id)])]);
  };
  const act = (what, list) => onAct(what, list, () => setPicked(null));
  const itemsOf = (list) => [
    !list.some((f) => gone.has(f.id)) && { label: w.moveMenu, icon: 'out', run: () => act('move', list) },
    { label: w.deleteMenu, icon: 'trash', danger: true, run: () => act('delete', list) },
  ];
  const toolsOf = (list) => [{ label: w.select, icon: 'select', run: () => toggle(list) }];
  const itemsOfFile = (f) => [
    ...(gone.has(f.id) ? [] : subtitlesOf([f], onSubtitles)),
    !gone.has(f.id) && { label: strings.common.details, icon: 'info', run: () => onDetails(f) },
    ...itemsOf([f]),
  ];
  // While selecting, a tap, a long press and a right click all select.
  const press = (list, name, items) => (!manage ? {} : pressable((at) => (picked ? toggle(list) : setMenu({ at, name, items, tools: toolsOf(list) })), () => toggle(list)));

  useEffect(() => {
    if (!picked) return;
    const key = (e) => { if (e.key === 'Escape' && !document.querySelector('dialog[open]')) setPicked(null); };
    document.addEventListener('keydown', key);
    return () => document.removeEventListener('keydown', key);
  }, [!picked]);

  const unknown = found?.unknown || [];
  return (
    <List.Provider value={{ picked, toggle, press, itemsOf, itemsOfFile, toolsOf, manage, wanted, gone }}>
      <div class="folder-path folder-line small muted">
        {!alone && <Box files={files} name={tree.path} />}<Icon name="folder" size={16} /><span class="wrap grow">{tree.path}</span>
        {manage && !picked && !alone && <Menu small label={fill(strings.common.moreFor, { name: tree.path.split('/').at(-1) || tree.path })} items={itemsOf(files)} tools={toolsOf(files)} />}
      </div>
      {tree.folders.map((d) => <Folder key={d.path} d={d} top />)}
      {tree.here.map((f) => <FileRow key={f.id} f={f} />)}
      {unknown.length > 0 && <p class="muted small">{fill(w.unknown, { episodes: unknown.slice(0, 6).map((e) => epCode(e.season, e.episode)).join(', ') + (unknown.length > 6 ? ` ${fill(strings.subtitles.andMore, { n: unknown.length - 6 })}` : '') })}</p>}
      {picked && (
        <div class="savebar bulkbar" role="region" aria-label={w.selection}>
          <button type="button" class="icon plain" aria-label={w.stopSelecting} title={w.stopSelecting} onClick={() => setPicked(null)}><Icon name="x" size={20} /></button>
          <span class="grow" role="status">{chosen.length ? summary(chosen) : w.nothingChosen}</span>
          {chosen.length < files.length
            ? <button type="button" class="icon plain" aria-label={w.selectAll} title={w.selectAll} onClick={() => setPicked(files.map((f) => f.id))}><Icon name="all" size={20} /><span>{strings.common.all}</span></button>
            : <button type="button" class="icon plain" aria-label={w.selectNone} title={w.selectNone} onClick={() => setPicked([])}><Icon name="select" size={20} /><span>{strings.common.none}</span></button>}
          <button type="button" class="icon plain" disabled={!chosen.length || chosen.some((f) => gone.has(f.id))} onClick={() => act('move', chosen)}><Icon name="out" size={20} /><span>{w.move}</span></button>
          <button type="button" class="icon plain" disabled={!chosen.length} onClick={() => act('delete', chosen)}><Icon name="trash" size={20} /><span>{strings.common.delete}</span></button>
        </div>
      )}
      {menu && <ItemMenu label={fill(strings.common.moreFor, { name: menu.name })} at={menu.at} head={<strong class="grow wrap">{menu.name}</strong>} tools={menu.tools} items={menu.items} onClose={() => setMenu(null)} />}
    </List.Provider>
  );
}

function Box({ files, name }) {
  const { picked, toggle } = useContext(List);
  if (!picked) return null;
  const n = files.filter((f) => picked.includes(f.id)).length;
  return <input type="checkbox" aria-label={`${w.select} ${name}`} checked={n === files.length} indeterminate={n > 0 && n < files.length} onClick={(e) => e.stopPropagation()} onChange={() => toggle(files)} />;
}

// Folder at the top looks as a season does, and one inside it as a line.
function Folder({ d, top }) {
  const { picked, press, itemsOf, toolsOf, manage } = useContext(List);
  const [open, setOpen] = useState(false);
  return (
    <div class={top ? `season ${open ? 'open' : ''}` : 'folder'}>
      <div class={`${top ? 'season-head' : 'folder-line'} pressable`} {...press(d.files, d.name, itemsOf(d.files))}>
        <Box files={d.files} name={d.name} />
        {top ? <SectionToggle open={open} title={d.name} line={summary(d.files)} onToggle={() => setOpen(!open)} /> : <button class="folder-head" aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? 'open' : 'right'} size={16} /><Icon name="folder" size={20} /><strong class="wrap">{d.name}</strong>
          <span class="muted small nowrap">{summary(d.files)}</span>
        </button>}
        {manage && !picked && <Menu small label={fill(strings.common.moreFor, { name: d.name })} items={itemsOf(d.files)} tools={toolsOf(d.files)} />}
      </div>
      {open && <div class={top ? 'episodes' : 'folder-files'}>{d.folders.map((x) => <Folder key={x.path} d={x} />)}{d.here.map((f) => <FileRow key={f.id} f={f} />)}</div>}
    </div>
  );
}

// FileRow shows a file and which of your languages it has subtitles in.
function FileRow({ f }) {
  const { picked, toggle, press, itemsOfFile, toolsOf, manage, wanted, gone } = useContext(List);
  const checked = wanted.some((l) => f.subtitles?.[l]);
  return (
    <div class={`file file-line pressable ${picked ? 'picking' : ''}`} {...press([f], shortName(f), itemsOfFile(f))} onClick={picked ? () => toggle([f]) : undefined}>
      <Box files={[f]} name={shortName(f)} />
      <div class="grow">
        <code>{fileName(f)}</code>
        <div class="stats muted small">
          <span>{gone.has(f.id) ? w.goneFromDisk : bytes(f.size)}</span>
          {checked && wanted.map((l) => (isThere(f, l) ? <b key={l}>{l.toUpperCase()}</b> : <b key={l} class="bad">{fill(strings.title.subtitleMissing, { language: l.toUpperCase() })}</b>))}
          {!checked && wanted.length > 0 && <span>{strings.title.notChecked}</span>}
        </div>
      </div>
      {manage && !picked && <Menu small label={fill(strings.common.moreFor, { name: shortName(f) })} items={itemsOfFile(f)} tools={toolsOf([f])} />}
    </div>
  );
}
