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
  function oops(e) { toast(e && e.message && e.name !== 'TypeError' ? e.message : 'The PC didn’t answer.', 5000, 'warn'); }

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
  // so that a swipe doesn't begin with drawing a pressed key.
  function pressable(el, run, hold, look) {
    var on = false, seen = false, x = 0, y = 0, timer, soon;
    if (!look) look = function (v) { el.classList.toggle('down', v); };
    function see(v) { clearTimeout(soon); if (v !== seen) { seen = v; look(v); } }
    function off() { on = false; see(false); clearTimeout(timer); }
    el.addEventListener('pointerdown', function (e) {
      if (e.button) return;
      on = true; x = e.clientX; y = e.clientY;
      if (hold) {
        clearTimeout(timer); timer = setTimeout(function () { if (on) { off(); hold(e); } }, 550);
        clearTimeout(soon); soon = setTimeout(function () { see(true); }, 70);
      } else see(true);
      if (el.hasPointerCapture && el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    });
    if (hold) el.addEventListener('pointermove', function (e) { if (on && Math.abs(e.clientX - x) + Math.abs(e.clientY - y) > 26) off(); });
    ['pointerup', 'pointerleave', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function () {
        var was = on;
        if (was && t === 'pointerup' && hold && !seen) { on = false; clearTimeout(timer); see(true); setTimeout(function () { if (!on) see(false); }, 130); } else off();
        if (was && t === 'pointerup') run();
      });
    });
    el.addEventListener('keydown', function (e) { if (e.target === el && (e.key === 'Enter' || e.key === ' ') && !e.repeat) { e.preventDefault(); run(); } });
  }

  // Dragging moves a level from where it is, so touching the far end by accident can't blast the speakers.
  // A tap beside the level nudges it by five.
  function slider(bar, get, put) {
    var fill = bar.firstElementChild, id = null, x0 = 0, v0 = 0, moved = false;
    var me = {
      busy: false,
      show: function (v) { fill.style.transform = 'translateX(' + (v - 100) + '%)'; fill.style.borderRightWidth = v > 0 ? '' : '0'; bar.setAttribute('aria-valuenow', v); }
    };
    bar.addEventListener('pointerdown', function (e) {
      if (id !== null || e.button > 0 || get() === null) return;
      id = e.pointerId; moved = false; x0 = e.clientX; v0 = get(); me.busy = true;
      try { bar.setPointerCapture(id); } catch (x) { }
      if (me.begin) me.begin();
    });
    bar.addEventListener('pointermove', function (e) {
      if (e.pointerId !== id) return;
      var d = e.clientX - x0;
      if (!moved && Math.abs(d) < 6) return;
      if (!moved) { moved = true; x0 += d; d = 0; }
      put(v0 + 100 * d / bar.clientWidth);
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
  return { trouble: trouble, $: $, text: text, toggle: toggle, make: make, post: post, toast: toast, oops: oops, busy: busy, calm: calm, pressable: pressable, slider: slider, limit: limit, sender: sender, memo: memo };
})();
