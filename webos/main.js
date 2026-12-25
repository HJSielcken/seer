// Finds seer and opens it. A classic script, as a page from a file can't load modules.
(function () {
  var $ = function (id) { return document.getElementById(id); };
  var form = $('form'), field = $('address'), busy = $('busy'), other = $('other'), wrong = $('wrong');
  var turn = 0; // of the search that is going on

  // seer allows no other page to read its answers, but anybody may see its icon.
  function isSeer(address) {
    return new Promise(function (resolve) {
      var icon = new Image(), timer = setTimeout(function () { done(false); }, 6000);
      function done(is) { clearTimeout(timer); icon.onload = icon.onerror = null; resolve(is); }
      icon.onload = function () { done(icon.naturalWidth === 192); };
      icon.onerror = function () { done(false); };
      icon.src = address + '/icon-192.png?tv=' + Date.now();
    });
  }

  // candidates are the addresses to try for what somebody typed.
  function candidates(text) {
    text = text.trim().replace(/\/+$/, '');
    if (!text) return [];
    if (/^https?:\/\//i.test(text)) return [text];
    return ['https://' + text, 'http://' + text].concat(/:\d+$/.test(text) ? [] : ['http://' + text + ':8484']);
  }

  function ask(isWrong) {
    turn++;
    form.hidden = false; busy.hidden = true; wrong.hidden = !isWrong;
    (field.value ? $('connect') : field).focus();
  }

  // open looks for seer, for as long as a TV that was just turned on needs for its
  // network. patience is in milliseconds.
  async function open(text, patience) {
    var mine = ++turn, until = Date.now() + patience, list = candidates(text);
    form.hidden = true; busy.hidden = false; other.hidden = !patience;
    if (patience) other.focus();
    // A moment to change the address, as nothing else on the TV can.
    var shown = new Promise(function (resolve) { setTimeout(resolve, patience ? 1200 : 0); });
    do {
      for (var i = 0; i < list.length; i++) {
        var is = await isSeer(list[i]);
        if (mine !== turn) return;
        if (!is) continue;
        await shown;
        if (mine !== turn) return;
        localStorage.setItem('address', list[i]);
        location.href = list[i] + '/';
        return;
      }
      await new Promise(function (resolve) { setTimeout(resolve, 1000); });
      if (mine !== turn) return;
    } while (Date.now() < until);
    ask(true);
  }

  form.addEventListener('submit', function (e) {
    e.preventDefault();
    if (field.value.trim()) open(field.value, 0); else field.focus();
  });
  other.addEventListener('click', function () { ask(false); });
  // Enter on the TV's keyboard sends no form by itself. On an empty field, OK opens
  // the keyboard again after Back closed it.
  field.addEventListener('keydown', function (e) {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    if (field.value.trim()) open(field.value, 0); else { field.blur(); setTimeout(function () { field.focus(); }, 200); }
  });
  addEventListener('keydown', function (e) {
    if (e.keyCode === 461) { // Back
      e.preventDefault();
      var system = window.webOSSystem || window.PalmSystem;
      if (system && system.platformBack) system.platformBack(); else window.close();
    }
    // Pressing beside everything with the pointer loses the focus.
    if (/^(Arrow|Enter)/.test(e.key) && document.activeElement === document.body) { e.preventDefault(); (form.hidden ? other : $('connect')).focus(); return; }
    if (e.key === 'ArrowDown' && document.activeElement === field) $('connect').focus();
    if (e.key === 'ArrowUp' && document.activeElement === $('connect')) field.focus();
  });

  function begin(returned) {
    var known = localStorage.getItem('address');
    field.value = known || '';
    // Coming back from the web app is how somebody picks another address.
    if (!known || returned) ask(false); else open(known, 20000);
  }
  // A page the browser kept is shown again without loading.
  addEventListener('pageshow', function (e) { if (e.persisted) begin(true); });
  var how = performance.getEntriesByType('navigation')[0];
  begin(!!how && how.type === 'back_forward');
})();
