// Finds seer and opens it. src/main.rs does the looking.
const $ = (id) => document.getElementById(id);
const { invoke } = window.__TAURI_INTERNALS__;
let turn = 0; // of the search that is going on

function ask(isWrong) {
  turn++;
  $('form').hidden = false; $('busy').hidden = true; $('wrong').hidden = !isWrong;
  $('field').focus();
}

// open looks for seer. patience is in milliseconds: a computer that just woke up has no
// network yet.
async function open(address, patience) {
  const mine = ++turn, until = Date.now() + patience;
  $('form').hidden = true;
  const slow = setTimeout(() => { if (mine === turn) $('busy').hidden = false; }, 400);
  for (;;) {
    const origin = await invoke('find', { address });
    if (mine !== turn) return;
    if (origin) { invoke('open', { origin }); return; }
    if (Date.now() >= until) { clearTimeout(slow); ask(true); return; }
    await new Promise((r) => setTimeout(r, 1000));
    if (mine !== turn) return;
  }
}

$('form').addEventListener('submit', (e) => { e.preventDefault(); if ($('field').value.trim()) open($('field').value, 0); });
$('other').addEventListener('click', () => ask(false));

invoke('start').then(({ address, words }) => {
  $('address').textContent = words.address;
  $('field').placeholder = words.addressHint;
  $('connect').textContent = words.connect;
  $('connecting').textContent = words.connecting;
  $('wrong').textContent = words.notSeer;
  $('other').textContent = words.otherAddress;
  $('field').value = address;
  if (address && !location.search) open(address, 20000); else ask(false);
});
