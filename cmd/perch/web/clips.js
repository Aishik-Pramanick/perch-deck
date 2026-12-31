/* The texts that were copied on the PC. They stay there; the tablet shows how they begin, and a tap pastes one. */
var Clips = (function () {
  'use strict';
  var $ = U.$, make = U.make, pressable = U.pressable, root = $('clips'), box = $('cliplist');
  var isOpen = false, timer, sig = '';
  function load() {
    clearTimeout(timer);
    fetch('/clips').then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j; }); })
      .then(function (s) { if (isOpen) U.calm('clips', function () { paint(s); }); }, function (e) { if (isOpen) { U.oops(e); close(); } })
      .then(function () { if (isOpen) timer = setTimeout(load, 1000); });
  }
  function note(t, more) { var p = make('div', 'cnote'), b = make('b'), s = make('span'); b.textContent = t; s.textContent = more; p.appendChild(b); p.appendChild(s); box.appendChild(p); return p; }
  function paint(s) {
    var now = JSON.stringify(s);
    if (now === sig) return;
    sig = now; box.innerHTML = '';
    $('clipclear').hidden = !s.on || !s.list.length;
    if (!s.on) {
      var on = make('button', 'big'); on.type = 'button'; on.textContent = 'Turn on';
      pressable(on, function () { U.post('/clips', { on: true }).then(load, U.oops); });
      note('Show what you copy on the PC', 'The last 20 texts appear here, and a tap pastes one where you are typing. They stay in the PC’s memory and are gone when Perch closes. What password managers copy is left out.').appendChild(on);
      return;
    }
    if (!s.list.length) { note('Nothing copied yet', 'Copy a text on the PC, and it appears here.'); return; }
    s.list.forEach(function (c) {
      var el = make('div', 'clip'), b = make('button', 'ctext'), x = make('button', 'cx'), t = make('span');
      b.type = x.type = 'button'; t.textContent = c.text.replace(/\n{2,}/g, '\n') + (c.more ? '…' : ''); b.appendChild(t);
      if (/^https?:\/\/\S+$/.test(c.text)) b.insertAdjacentHTML('afterbegin', glyph('link'));
      x.innerHTML = glyph('x'); x.setAttribute('aria-label', 'Remove');
      pressable(b, function () { U.post('/clips/' + c.id + '/paste').then(function () { U.toast('Pasted', 1400, 'paste'); }, U.oops); }, function () { });
      pressable(x, function () { U.post('/clips/' + c.id + '/drop').then(load, U.oops); });
      el.appendChild(b); el.appendChild(x); box.appendChild(el);
    });
  }
  function show(on) {
    if (on === isOpen) return;
    isOpen = on; clearTimeout(timer); U.busy(280);
    if (on) { root.hidden = false; root.offsetWidth; load(); } // measured once, so that it slides in from the side
    U.toggle(root, 'open', on); $('clipback').hidden = !on;
    if (!on) setTimeout(function () { if (!isOpen) { root.hidden = true; box.innerHTML = ''; sig = ''; } }, 260); // nothing of it stays on the glass
  }
  function close() { show(false); }
  $('clipclose').innerHTML = glyph('x');
  pressable($('clipclose'), close); pressable($('clipback'), close);
  pressable($('clipclear'), function () { U.post('/clips/0/drop').then(load, U.oops); });
  return { open: function () { show(true); }, close: close };
})();
