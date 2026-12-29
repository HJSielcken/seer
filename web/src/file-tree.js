// The files of a title by folder, the same as core/model's FileTree.kt.

const byName = (a, b) => a.name.localeCompare(b.name, 'en', { numeric: true });
const shared = (a, b) => { const i = a.findIndex((part, n) => part !== b[n]); return i < 0 ? a : a.slice(0, i); };

// fileTree is the deepest folder that all files share, with the folders in it.
// A folder with only a folder in it is one with that. files are all in a
// folder, here those that are in none of the folders inside.
export function fileTree(files, above = 0) {
  const dirs = files.map((f) => f.path.split('/').slice(0, -1));
  const path = dirs.length ? dirs.reduce(shared) : [];
  const deeper = new Map();
  files.forEach((f, i) => {
    const next = dirs[i][path.length];
    if (next !== undefined) deeper.set(next, [...(deeper.get(next) || []), f]);
  });
  return {
    path: path.join('/') || '/',
    name: path.slice(above).join('/'),
    files,
    here: files.filter((f, i) => dirs[i].length === path.length),
    folders: [...deeper.values()].map((list) => fileTree(list, path.length)).sort(byName),
  };
}

// asRows is a tree of which the page shows the folders as rows. When there is
// none inside, that is the shared folder itself, in the one above.
export function asRows(tree) {
  if (tree.folders.length || tree.path === '/') return tree;
  const parts = tree.path.split('/');
  return { ...tree, path: parts.slice(0, -1).join('/') || '/', here: [], folders: [{ ...tree, name: parts.at(-1) }] };
}
