/* What the tablet's screens share. */
var U = (function () {
  'use strict';
  function $(id) { return document.getElementById(id); }
  function text(el, s) { if (el.textContent !== s) el.textContent = s; }
  function toggle(el, cls, on) { if (el.classList.contains(cls) !== !!on) el.classList.toggle(cls); }
  function make(tag, cls) { var e = document.createElement(tag); if (cls) e.className = cls; return e; }
  function post(path, body) {
    return fetch(path, { method: 'POST', headers: { 'X-PC-Deck': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) })
      .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j; }); });
  }
  // Trouble on this page goes into the PC's log, since nobody can look into the tablet.
  var told = 0;
  function trouble(e) {
    if (told++ > 8) return;
    var s = e && (e.stack || e.message) || String(e);
    try { post('/trouble', { text: String(s).slice(0, 900) }).catch(function () { }); } catch (x) { }
  }
  window.addEventListener('error', function (e) { if (e.message) trouble(e.error || e.message + ' ' + e.filename + ':' + e.lineno); });
  window.addEventListener('unhandledrejection', function (e) { if (e.reason && e.reason.name !== 'TypeError') trouble(e.reason); });

  function toast(m, ms, what) { Island.say(m, ms, what); }
  function oops(e) { wrong(); toast(e && e.message && e.name !== 'TypeError' ? e.message : 'The PC didn’t answer.', 5000, 'warn'); }

  // While a finger swipes or something moves, work that can wait does.
  var quiet = 0, later = {}, waits = null;
  function busy(ms) { quiet = Math.max(quiet, performance.now() + ms); }
  function calm(name, f) { // runs f now, or the newest f of that name once it is quiet again
    if (performance.now() >= quiet) { f(); return; }
    later[name] = f;
    if (!waits) waits = setTimeout(function again() {
      var left = quiet - performance.now();
      if (left > 0) { waits = setTimeout(again, left + 5); return; }
      var l = later; waits = null; later = {};
      for (var n in l) l[n]();
    }, quiet - performance.now() + 5);
  }

  // Press feedback starts on touch; the action runs on release over the same key. With hold, a finger that
  // moves is a swipe and not a press, and one that stays does something else. There the look waits a moment,
  // so that a swipe doesn't begin with drawing a pressed key. Keys vibrate at once, as real ones do. Only in lists
  // that people scroll again and again it waits for the next report of the glass.
  function none() { } // for a key in a list that can be swiped and has nothing more to do
  function now() { } // for a button that acts when the finger lands, because nothing can go wrong with it
  function pressable(el, run, hold, look) {
    var on = false, seen = false, felt = 0, x = 0, y = 0, timer, soon, shake, quick = hold === now;
    if (quick) hold = null;
    if (!look) look = function (v) { el.classList.toggle('down', v); };
    function see(v) { clearTimeout(soon); if (v !== seen) { seen = v; look(v); } }
    function click() { clearTimeout(shake); if (!felt) { felt = performance.now(); if (!('still' in el.dataset)) buzz('press'); } }
    function off() { on = false; see(false); clearTimeout(timer); clearTimeout(shake); }
    el.addEventListener('pointerdown', function (e) {
      if (e.button) return;
      on = true; felt = 0; x = e.clientX; y = e.clientY;
      arrived(performance.now() - e.timeStamp);
      if (hold && !el.closest('.page')) shake = setTimeout(click, 15); else click();
      if (hold) { // it may become a swipe, so wait for a moment whether the finger stays
        clearTimeout(timer); timer = setTimeout(function () { if (on) { off(); if (hold !== none) buzz('firm'); hold(e); } }, 550);
        clearTimeout(soon); soon = setTimeout(function () { see(true); }, 25);
      } else { see(true); if (quick) run(); }
      if (el.hasPointerCapture && el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    });
    if (hold) el.addEventListener('pointermove', function (e) {
      if (!on) return;
      var far = Math.abs(e.clientX - x) + Math.abs(e.clientY - y);
      if (far > 5) { clearTimeout(soon); clearTimeout(shake); }
      if (far > 26) off();
    });
    ['pointerup', 'pointerleave', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function () {
        var was = on;
        if (was && t === 'pointerup' && hold && !seen) { on = false; clearTimeout(timer); see(true); setTimeout(function () { if (!on) see(false); }, 130); } else off();
        if (was && t === 'pointerup') { click(); if (performance.now() - felt > 150 && !('still' in el.dataset)) buzz('up'); if (!quick) run(); } // as Android's own keys do
      });
    });
    el.addEventListener('keydown', function (e) { if (e.target === el && (e.key === 'Enter' || e.key === ' ') && !e.repeat) { e.preventDefault(); run(); } });
  }

  // Dragging moves a level from where it is, so touching the far end by accident can't blast the speakers.
  // A tap beside the level nudges it by five.
  function slider(bar, get, put, kind) {
    var fill = bar.firstElementChild, id = null, x0 = 0, v0 = 0, moved = false, line = 0, stopped = false;
    // A notch at each tenth, and a firmer one where it can't go on.
    function feel(want) {
      var v = get(), now = Math.floor(v / 10), end = Math.abs(want - v) > 1.5;
      if (end && !stopped) buzz('firm'); else if (now !== line && !end) buzz(kind || 'notch', true);
      line = now; stopped = end;
    }
    var me = {
      busy: false,
      show: function (v) { fill.style.transform = 'translateX(' + (v - 100) + '%)'; fill.style.borderRightWidth = v > 0 ? '' : '0'; bar.setAttribute('aria-valuenow', v); }
    };
    bar.addEventListener('pointerdown', function (e) {
      if (id !== null || e.button > 0 || get() === null) return;
      id = e.pointerId; moved = false; x0 = e.clientX; v0 = get(); me.busy = true; stopped = false;
      line = Math.floor(v0 / 10);
      try { bar.setPointerCapture(id); } catch (x) { }
      if (me.begin) me.begin();
    });
    bar.addEventListener('pointermove', function (e) {
      if (e.pointerId !== id) return;
      var d = e.clientX - x0;
      if (!moved && Math.abs(d) < 6) return;
      if (!moved) { moved = true; x0 += d; d = 0; }
      var want = v0 + 100 * d / bar.clientWidth;
      put(want); feel(want);
    });
    ['pointerup', 'pointercancel'].forEach(function (t) {
      bar.addEventListener(t, function (e) {
        if (e.pointerId !== id) return;
        id = null; me.busy = false;
        if (!moved && t === 'pointerup') { var r = bar.getBoundingClientRect(); put(get() + (100 * (e.clientX - r.left) / r.width > get() ? 5 : -5)); }
      });
    });
    bar.addEventListener('keydown', function (e) {
      var d = { ArrowRight: 2, ArrowUp: 2, ArrowLeft: -2, ArrowDown: -2 }[e.key];
      if (d && get() !== null) { e.preventDefault(); if (me.begin) me.begin(); put(get() + d); }
    });
    return me;
  }
  function limit(v) { return Math.max(0, Math.min(100, Math.round(v))); }
  // One request at a time, always finishing with the newest value.
  function sender(path, body, after) {
    var busy = false, next = null;
    return function (v) {
      next = next && typeof v === 'object' ? Object.assign(next, v) : v; // two bars at once: keep both
      if (busy) return;
      busy = true;
      (function go() {
        var q = next; next = null;
        post(path, body(q)).catch(oops).then(function () { if (next !== null) go(); else { busy = false; after(); } });
      })();
    };
  }

  // The tablet's browser storage is off, so the PC keeps these.
  var memos = {};
  try { memos = JSON.parse(document.documentElement.dataset.memo) || {}; } catch (x) { }
  function memo(name, value) {
    if (value === undefined) return memos[name] || '';
    memos[name] = value;
    post('/memo', { name: name, value: value }).catch(function () { });
  }
  // What the PC changed. The tablet shows at once how it feels.
  function memosFrom(m) { for (var k in m) memos[k] = m[k]; if (m.padbuzz) { shook = 0; buzz('press', true); } }

  // ---- vibration ----
  // The motors in tablets turn a weight. They need about 25 ms before anyone feels them, many don't run any
  // shorter, and they need as long again to stop. The longer one runs, the stronger it feels. So: few vibrations
  // with room between them, clearly different in length, and only while the finger is still on the glass.
  // From 210 on Android does it as for its own keys, the way the tablet's maker has tuned it: 210 and a number of
  // HapticFeedbackConstants.
  // pad.go has the same for the touchpad.
  var OWN = -1, app = window.DeckApp && DeckApp.buzz ? DeckApp : null, shook = 0, rests = 0, saves, motor = app && app.motor ? app.motor() : '';
  function shakes() { return !!app && app.shakes(); }
  function shakeLevel(v) { // OWN, 0 for off, or a strength from 1 to 10
    if (v === undefined) { v = parseInt(memo('padbuzz'), 10); return v >= 0 && v <= 10 ? v : OWN; }
    memos.padbuzz = v === OWN ? 'own' : String(v);
    clearTimeout(saves); saves = setTimeout(function () { memo('padbuzz', memos.padbuzz); }, 250); // not for each step of a slider
  }
  function shakeOf(kind, level) {
    if (level === OWN) return { notch: 214, key: 213, press: 211, firm: 210, up: 218 }[kind];
    if (!level || kind === 'up') return 0;
    return Math.max(25, Math.round((20 + 8 * level) * { notch: .6, key: .8, press: 1, firm: 1.5 }[kind]));
  }
  function buzz(kind, slides) {
    if (!app) return;
    var now = performance.now(), level = shakeLevel(), how = shakeOf(kind, level), long = how < 210 ? how : 40;
    if (!how) return;
    if (kind === 'firm' && now < rests + 45) { setTimeout(function () { buzz('firm'); }, rests + 50 - now); return; } // or it would melt into the one before
    if (now - shook < (slides || kind === 'notch' ? Math.max(115, long * 2) : 45)) return;
    shook = now; rests = now + long; app.buzz(how);
  }
  // How long a touch takes from the glass to here, once, for the log on the PC.
  var came = [];
  function arrived(ms) {
    if (!motor || came.length === 30 || came.push(ms) < 30) return;
    var l = came.slice().sort(function (p, q) { return p - q; });
    calm('came', function () { post('/motor', { text: '30 presses came here after ' + l[15].toFixed(1) + ' ms, one after ' + l[29].toFixed(1) + ' ms' }).catch(none); });
  }
  function wrong() { buzz('firm'); setTimeout(function () { buzz('firm'); }, 240); }
  if (motor) setTimeout(function () { post('/motor', { text: motor }).catch(function () { }); }, 3000);

  // The browser's quickest news of a finger. In a page within a page, as on the website, its places are wrong.
  var rawMove = 'onpointerrawupdate' in window && window.parent === window;

  return { none: none, buzz: buzz, shakes: shakes, shakeLevel: shakeLevel, OWN: OWN, now: now, memosFrom: memosFrom, rawMove: rawMove, trouble: trouble, $: $, text: text, toggle: toggle, make: make, post: post, toast: toast, oops: oops, busy: busy, calm: calm, pressable: pressable, slider: slider, limit: limit, sender: sender, memo: memo };
})();
