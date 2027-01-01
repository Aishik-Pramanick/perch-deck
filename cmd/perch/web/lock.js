/* The lock screen. Plain on purpose, like the deck. What you type goes straight to the PC and is never kept. */
(function () {
  'use strict';
  function $(id) { return document.getElementById(id); }
  function text(el, s) { if (el.textContent !== s) el.textContent = s; }
  var inDeck = window.parent !== window, root = $('lock'), pin = '', busy = false, now = null, ASK = 'Enter your Windows PIN';

  function fit() { document.documentElement.style.fontSize = Math.min(window.innerWidth / 80, window.innerHeight / 50) + 'px'; }
  // The tablet's keyboard makes the window shorter; keep the size so nothing jumps.
  var width = 0;
  window.addEventListener('resize', function () { if (window.innerWidth !== width) { width = window.innerWidth; fit(); } });
  width = window.innerWidth; fit();

  function post(path, body) {
    return fetch(path, { method: 'POST', headers: { 'X-PC-Deck': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) })
      .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j; }); });
  }
  function say(s, bad) { text($('say'), s); root.classList.toggle('bad', !!bad); }
  function dots() {
    var d = $('dots');
    while (d.childNodes.length > pin.length) d.removeChild(d.lastChild);
    while (d.childNodes.length < pin.length) d.appendChild(document.createElement('i'));
  }
  function clear() { pin = ''; $('secret').value = ''; dots(); }
  function setBusy(b) { busy = b; root.classList.toggle('busy', b); }
  function reset() { clear(); setBusy(false); say(ASK); }

  function submit(secret) {
    if (busy || !secret || (now && now.wait)) return;
    setBusy(true);
    say('Checking');
    post('/lock/unlock', { secret: secret }).then(function () { say('Unlocked'); clear(); }, function (e) {
      clear(); setBusy(false);
      say(e.name === 'TypeError' ? 'The PC didn’t answer. Try again.' : e.message, true);
    });
  }

  function pressable(el, run, quick) { // quick acts when the finger lands
    var on = false;
    el.addEventListener('pointerdown', function (e) {
      if (e.button) return;
      on = true; el.classList.add('down'); if (quick) run();
      if (el.hasPointerCapture && el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    });
    ['pointerup', 'pointerleave', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function () { if (on && !quick && t === 'pointerup') run(); on = false; el.classList.remove('down'); });
    });
    el.addEventListener('keydown', function (e) { if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) { e.preventDefault(); run(); } });
  }

  ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'back', '0', 'go'].forEach(function (k) {
    var b = document.createElement('button');
    b.type = 'button';
    if (k === 'back' || k === 'go') {
      b.className = k; b.innerHTML = glyph(k === 'go' ? 'enter' : 'erase');
      b.setAttribute('aria-label', k === 'go' ? 'Unlock' : 'Delete');
    } else b.textContent = k;
    pressable(b, function () {
      if (busy || (now && now.wait)) return;
      if (k === 'go') { submit(pin); return; }
      if (root.classList.contains('bad')) say(ASK);
      pin = k === 'back' ? pin.slice(0, -1) : (pin + k).slice(0, 32);
      dots();
    }, k !== 'go');
    $('pad').appendChild(b);
  });

  var words = false;
  $('swap').addEventListener('click', function () {
    words = !words; clear();
    ASK = words ? 'Enter your Windows password' : 'Enter your Windows PIN';
    say(ASK);
    $('pad').hidden = $('dots').hidden = words; $('word').hidden = !words;
    text($('swap'), words ? 'Use a PIN instead' : 'Use a password instead');
    if (words) $('secret').focus();
  });
  $('word').addEventListener('submit', function (e) { e.preventDefault(); $('secret').blur(); submit($('secret').value); });

  Array.prototype.forEach.call(document.querySelectorAll('[data-power]'), function (b) {
    var what = b.dataset.power, name = b.querySelector('b'), label = name.textContent, asked = false, timer;
    b.querySelector('span').innerHTML = glyph(what);
    function calm() { asked = false; b.classList.remove('lit'); name.textContent = label; }
    pressable(b, function () {
      if (!asked) { asked = true; b.classList.add('lit'); name.textContent = 'Tap again'; timer = setTimeout(calm, 3000); return; }
      clearTimeout(timer); calm();
      post('/lock/power/' + what).catch(function (e) { say(e.message, true); });
    });
  });
  document.addEventListener('contextmenu', function (e) { e.preventDefault(); });

  var opened = 0;
  function onState(s) {
    var was = now;
    now = s;
    Theme.set(s.look);
    text($('time'), s.time); text($('half'), s.half || ''); text($('date'), s.date);
    var open = s.state === 'open', leaving = s.state === 'leaving';
    root.classList.toggle('wait', s.wait > 0 && !open);
    if (s.wait > 0 && !open) say('Too many tries. Sign in on the PC, or wait ' + (s.wait > 60 ? Math.ceil(s.wait / 60) + ' minutes.' : s.wait + ' seconds.'), true);
    else if (was && was.wait) say(ASK);
    if (!was || was.state !== s.state) { opened = Date.now(); reset(); }
    $('sign').hidden = $('power').hidden = open || leaving; $('open').hidden = !open && !leaving;
    if (leaving) text($('open'), 'Signing out');
    document.documentElement.classList.toggle('off', s.state === 'off');
    if (s.state === 'off') { if (window.DeckApp && window.DeckApp.off) window.DeckApp.off(); return; }
    if (!open) return;
    if (inDeck) return; // the deck is underneath and shows itself
    if (s.app) { location.replace('/'); return; }
    text($('open'), 'Signing in');
    setTimeout(function () { if (now.state === 'open' && !now.app && Date.now() - opened > 39000) text($('open'), 'You’re signed in. Open Perch on your PC to see the deck.'); }, 40000);
  }
  var ev = new EventSource('/lock/events');
  ev.onmessage = function (e) { onState(JSON.parse(e.data)); };
  ev.onerror = function () { if (ev.readyState === 2) setTimeout(function () { location.reload(); }, 3000); };
})();
