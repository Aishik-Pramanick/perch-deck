/* Draw mode: this screen measures the touch, smooths it and works out the thickness; the PC turns that
   into pen input. Plain on purpose, like the deck: it runs on a slow tablet. */
var Draw = (function () {
  'use strict';
  function $(id) { return document.getElementById(id); }
  function make(tag, cls) { var e = document.createElement(tag); if (cls) e.className = cls; return e; }
  var AWAY = 0, HOVER = 1, DOWN = 2;
  // A touch this wide is a hand (1280 units across the screen, so about 25 mm). A firm fingertip reaches
  // 113 units on the tablet this was made for, so anything narrower has to be judged by how it moves.
  var HAND = 150;
  var SETTLE = 350;     // ms a touch may lie still before it counts as a resting hand
  var set = null, screens = [], screen = { w: 16, h: 9 };
  var root = $('draw'), pad = $('pad'), isOpen = false, hidden = false;
  var rem = 16, rect = { left: 0, top: 0, width: 1, height: 1 };

  // ---- connection ----
  var ws = null, retry = null;
  function send(m) { if (ws && ws.readyState === 1) ws.send(JSON.stringify(m)); }
  function connect() {
    clearTimeout(retry);
    if (!isOpen) return;
    var s = ws = new WebSocket('ws://' + location.host + '/draw');
    s.onopen = function () { sentView = ''; layout(); };
    s.onmessage = function (e) {
      if (s !== ws) return;
      if (typeof e.data !== 'string') { picture(e.data); return; }
      var m = JSON.parse(e.data);
      if (m.error) { toast(m.error); return; }
      set = m.settings; screens = m.screens || []; screen = m.screen;
      paint(); layout();
    };
    s.onclose = function () { if (s === ws) { drop(); ws = null; if (isOpen) retry = setTimeout(connect, 700); } };
  }
  function change(o) { for (var k in o) set[k] = o[k]; paint(); layout(); send({ set: o }); }

  function toast(m) { U.toast(m, 5000, 'warn'); }

  // ---- layout ----
  var trace = $('trace'), pic = $('pic'), ink = trace.getContext('2d', { desynchronized: true }), pg = pic.getContext('2d', { alpha: false });
  var sentView = '', scale = 1;
  function layout() {
    if (!isOpen || !set) return;
    rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
    var wide = set.wide, side = wide ? 1 : 14.5, top = 5.5, maxW = 80 - side - 1, maxH = 50 - top - (wide ? .6 : 1);
    var w = Math.min(maxW, maxH * screen.w / screen.h), h = w * screen.h / screen.w;
    var x = set.left ? 1 + (wide ? (maxW - w) / 2 : maxW - w) : side + (wide ? (maxW - w) / 2 : 0);
    var css = pad.style;
    css.left = x + 'rem'; css.top = top + 'rem'; css.width = w + 'rem'; css.height = h + 'rem';
    $('pkeys').style.left = (set.left ? 66.25 : 1) + 'rem';
    $('drawbar').style.left = (set.left || wide ? 1 : side) + 'rem';
    $('drawbar').style.width = maxW + 'rem';
    $('pensheet').style.left = (set.left ? 1 + maxW - 43 : 36) + 'rem';
    rect = pad.getBoundingClientRect();
    var dpr = window.devicePixelRatio || 1, pw = Math.round(rect.width * dpr), ph = Math.round(rect.height * dpr);
    if (trace.width !== pw || trace.height !== ph) { trace.width = pic.width = pw; trace.height = pic.height = ph; }
    scale = pw / rect.width;
    ink.lineCap = 'round'; ink.strokeStyle = ink.fillStyle = Theme.is.accent;
    var view = set.view && !hidden ? [pw, ph] : [0, 0];
    if (sentView !== view.join()) { sentView = view.join(); send({ view: view }); }
    pic.hidden = !set.view;
    $('padsay').hidden = set.view || touched;
  }
  var touched = false;
  function picture(blob) {
    function done(img) {
      if (set && set.view) pg.drawImage(img, 0, 0, pic.width, pic.height);
      if (img.close) img.close();
      send({ got: true });
      if (penId === null && Date.now() - lifted > 200) wipe();
    }
    function bad() { send({ got: true }); }
    if (window.createImageBitmap) { createImageBitmap(blob).then(done, bad); return; }
    var im = new Image(), u = URL.createObjectURL(blob);
    im.onload = function () { URL.revokeObjectURL(u); done(im); };
    im.onerror = bad; im.src = u;
  }

  // ---- what the touchscreen can measure ----
  var seen = { type: '', size: [1e9, 0], force: [1e9, 0], n: 0, gap: 0 }, lastMove = 0;
  function learn(e) {
    var s = Math.max(e.width || 0, e.height || 0) * 16 / rem, f = e.pressure || 0;
    seen.type = e.pointerType; seen.n++;
    if (s < 400) { seen.size[0] = Math.min(seen.size[0], s); seen.size[1] = Math.max(seen.size[1], s); }
    if (f > 0) { seen.force[0] = Math.min(seen.force[0], f); seen.force[1] = Math.max(seen.force[1], f); }
    return s;
  }
  // The tip's own range, from the middle of recent strokes. A resting hand must not stretch it.
  var tips = [], hands = [1e9, 0], range = null, kept = '', keeper;
  function middle(k) {
    var v = tips.map(function (t) { return t[k]; }).sort(function (a, b) { return a - b; });
    return [v[Math.floor(v.length * .06)], v[Math.floor(v.length * .94)]];
  }
  // The range grows at once and shrinks slowly, so a minute of firm drawing doesn't make every touch jumpy.
  try { range = JSON.parse(U.memo('tip')); } catch (x) { }
  if (!range || !(range.hi > range.lo)) range = null;
  function measure() {
    if (tips.length < 40) return;
    var f = middle(0), w = middle(1);
    if (range && range.k && (f[1] - f[0]) / f[1] > .25) range = null; // it does report force after all, which is the better measure
    var k = range ? range.k : (f[1] - f[0]) / f[1] > .12 ? 0 : 1, r = k ? w : f;
    if (!range && !((r[1] - r[0]) / r[1] > .12)) return;
    if (!range) range = { k: k, lo: r[0], hi: r[1] };
    range.lo += (r[0] - range.lo) * (r[0] < range.lo ? 1 : .03);
    range.hi += (r[1] - range.hi) * (r[1] > range.hi ? 1 : .03);
    if (range.hi - range.lo < range.hi * .4) range.lo = range.hi * .6;
    var keep = JSON.stringify(range, function (k, v) { return typeof v === 'number' ? Math.round(v * 1000) / 1000 : v; });
    if (keep !== kept) { kept = keep; clearTimeout(keeper); keeper = setTimeout(function () { U.memo('tip', kept); }, 5000); }
  }
  function width(e) { return Math.max(e.width || 0, e.height || 0) * 16 / rem; }
  function between(v, r) { return Math.max(0, Math.min(1, (v - r[0]) / (r[1] - r[0]))); }

  // ---- strokes ----
  // Smoothing follows the hand closely when it is fast and steadies it when it is slow (a "one euro" filter).
  var LEVEL = [null, { cut: 2.6, beta: .035 }, { cut: .9, beta: .007 }];
  var f = null, press = 0, speed = 0, aim = false, aimLocked = false, right = false, rightNow = false;
  function alpha(cut, dt) { var t = 1 / (2 * Math.PI * cut); return 1 / (1 + t / dt); }
  function begin(x, y, t) {
    f = { x: x, y: y, t: t, rx: x, ry: y, vx: 0, vy: 0, mx: x, my: y, mp: .2, sx: x, sy: y };
    press = set.press === 'full' ? .7 : .2; speed = 0;
    rightNow = right;
    measure();
    clearTimeout(wiper);
    queue(x, y, press);
  }
  function thickness(e, dt) {
    var want;
    if (e.pointerType === 'pen' && e.pressure > 0) return e.pressure;
    if (set.press === 'full') return .7;
    if (set.press === 'touch') {
      want = range ? between(range.k ? width(e) : e.pressure, [range.lo, range.hi]) : .5;
      want = .12 + .88 * want;
    } else {
      want = .92 - .72 * Math.min(1, speed / (120 * rem)); // rem per second: slow is thick, fast is thin
    }
    return press + (want - press) * Math.min(1, dt * 14);
  }
  function move(e, x, y, t) {
    var dt = Math.max(.001, Math.min(.1, (t - f.t) / 1000)), v = Math.sqrt((x - f.rx) * (x - f.rx) + (y - f.ry) * (y - f.ry)) / dt;
    if (x === f.rx && y === f.ry && t - f.t < 4) return;
    speed += (v - speed) * Math.min(1, dt * 25);
    var L = LEVEL[set.steady], nx = x, ny = y;
    if (L) {
      var ad = alpha(1.5, dt);
      f.vx += ad * ((x - f.rx) / dt - f.vx); f.vy += ad * ((y - f.ry) / dt - f.vy);
      var a = alpha(L.cut + L.beta * Math.sqrt(f.vx * f.vx + f.vy * f.vy) * 16 / rem, dt);
      nx = f.x + a * (x - f.x); ny = f.y + a * (y - f.y);
    }
    press = thickness(e, dt);
    f.rx = x; f.ry = y; f.t = t;
    if (!L) { f.x = x; f.y = y; queue(x, y, press); return; }
    // A curve through the middles of the steps, so a quick stroke has no corners.
    var mx = (f.x + nx) / 2, my = (f.y + ny) / 2;
    var n = Math.max(1, Math.min(8, Math.ceil(Math.sqrt((mx - f.mx) * (mx - f.mx) + (my - f.my) * (my - f.my)) / (rem * .25))));
    for (var i = 1; i <= n; i++) {
      var u = i / n, w = 1 - u;
      queue(w * w * f.mx + 2 * w * u * f.x + u * u * mx, w * w * f.my + 2 * w * u * f.y + u * u * my, f.mp + (press - f.mp) * u);
    }
    f.x = nx; f.y = ny; f.mx = mx; f.my = my; f.mp = press;
  }
  function finish() {
    if (!f) return;
    if (f.sx !== f.rx || f.sy !== f.ry) queue(f.rx, f.ry, press * .8); // reach the place where the tip left
    flush();
    var p = spot(f.rx, f.ry);
    send({ s: HOVER, r: rightNow, p: [[p[0], p[1], 0]] });
    f = null; lifted = Date.now();
    clearTimeout(wiper);
    wiper = setTimeout(wipe, 700);
    send({ about: { type: seen.type, size: seen.size.map(round), force: seen.force.map(round), ms: Math.round(seen.gap), n: seen.n, tipForce: tips.length ? middle(0).map(round) : [], tipWidth: tips.length ? middle(1).map(round) : [], hand: hands[1] ? hands.map(round) : [], skipped: skipped } });
  }
  function round(v) { return Math.round(v * 100) / 100; }

  // ---- sending, and a line on the glass that shows at once ----
  var out = [], lastSent = 0, lifted = 0, wiper;
  function spot(x, y) {
    return [Math.round(Math.max(0, Math.min(1, (x - rect.left) / rect.width)) * 1e5) / 1e5, Math.round(Math.max(0, Math.min(1, (y - rect.top) / rect.height)) * 1e5) / 1e5];
  }
  function queue(x, y, p) {
    var s = spot(x, y);
    out.push([s[0], s[1], Math.round(p * 1000) / 1000]);
    var X = (x - rect.left) * scale, Y = (y - rect.top) * scale;
    if (aiming()) {
      ink.clearRect(0, 0, trace.width, trace.height);
      ink.lineWidth = 2 * scale;
      ink.beginPath(); ink.arc(X, Y, rem * .6 * scale, 0, 7); ink.stroke();
    } else {
      ink.lineWidth = (1 + 5 * p) * rem / 16 * scale;
      ink.beginPath(); ink.moveTo((f.sx - rect.left) * scale, (f.sy - rect.top) * scale); ink.lineTo(X, Y); ink.stroke();
    }
    f.sx = x; f.sy = y;
  }
  function aiming() { return aim || aimLocked; }
  function flush() {
    if (!out.length) return;
    send({ s: aiming() ? HOVER : DOWN, r: rightNow, p: out });
    out = []; lastSent = Date.now();
  }
  function wipe() { ink.clearRect(0, 0, trace.width, trace.height); }
  setInterval(function () { // a still pen has to be repeated, or the PC lifts it
    if (f && Date.now() - lastSent > 180) { out.push(spot(f.sx, f.sy).concat(Math.round(press * 1000) / 1000)); flush(); }
  }, 100);

  // ---- which touch is the pen ----
  var touches = {}, penId = null, realPen = 0, travel = 0;
  var skipped = { wide: 0, second: 0, still: 0 }; // touches that were left out, for the PC's log
  // Without this, the browser holds back the first millimetres of every touch in case it is a tap.
  pad.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
  $('ring').addEventListener('touchstart', function (e) { if (e.cancelable && !$('ringmode').contains(e.target)) e.preventDefault(); }, { passive: false });
  function each(fn) { for (var id in touches) fn(touches[id], id); }
  function start(id) {
    var t = touches[id];
    penId = id; t.role = 'pen'; travel = 0;
    clearTimeout(t.timer);
    each(function (o) { if (o !== t) { o.role = 'hand'; o.helped = o.passed = true; clearTimeout(o.timer); } }); // passed: it was here before the tip
    begin(t.x, t.y, t.t);
    t.held.forEach(function (h) { move(h, h.clientX, h.clientY, h.timeStamp); });
    t.held = [];
    flush();
  }
  function copy(e) { return { clientX: e.clientX, clientY: e.clientY, timeStamp: e.timeStamp, width: e.width, height: e.height, pressure: e.pressure, pointerType: e.pointerType }; }
  pad.addEventListener('pointerdown', function (e) {
    if (!set || e.button > 0) return;
    e.preventDefault();
    if (!$('pensheet').hidden) { sheet(false); return; }
    if (!touched) { touched = true; layout(); }
    var pen = e.pointerType === 'pen', size = learn(e), id = String(e.pointerId);
    if (pen) realPen = Date.now(); else if (Date.now() - realPen < 600) return;
    if (e.isPrimary) each(function (o, i) { end(i); }); // the first finger down: nothing else can still be here
    try { pad.setPointerCapture(e.pointerId); } catch (x) { }
    var t = touches[id] = { x: e.clientX, y: e.clientY, t: e.timeStamp, role: 'wait', held: [], helped: penId !== null };
    if (pen) { if (penId !== null) end(penId); start(id); return; }
    if (penId !== null) { t.role = 'hand'; skipped.second++; return; }
    if (size > HAND) { t.role = 'hand'; skipped.wide++; return; }
    if (!set.rest) { start(id); return; }
    // A hand lies still when it lands; a tip moves or leaves again. So wait for one of the two.
    t.timer = setTimeout(function () {
      var others = 0;
      each(function (o) { if (o !== t) others++; });
      if (t.role !== 'wait') return;
      if (!others) start(id); // a finger on its own is always meant
      else { t.role = 'hand'; skipped.still++; }
    }, SETTLE);
  });
  function onMove(e) {
    var id = String(e.pointerId), t = touches[id];
    if (!t) return;
    var list = e.getCoalescedEvents ? e.getCoalescedEvents() : [];
    if (!list.length) list = [e];
    if (t.role === 'pen') {
      for (var i = 0; i < list.length; i++) { travel += Math.abs(list[i].clientX - f.rx) + Math.abs(list[i].clientY - f.ry); learn(list[i]); tips.push([list[i].pressure || 0, width(list[i])]); move(list[i], list[i].clientX, list[i].clientY, list[i].timeStamp); }
      if (tips.length > 600) tips.splice(0, 200);
      if (lastMove && e.timeStamp - lastMove < 100) seen.gap += ((e.timeStamp - lastMove) / list.length - seen.gap) * .05;
      lastMove = e.timeStamp;
      flush();
      return;
    }
    var size = learn(e);
    if (t.role === 'hand') { hands[0] = Math.min(hands[0], size); hands[1] = Math.max(hands[1], size); }
    var far = Math.max(Math.abs(e.clientX - t.x), Math.abs(e.clientY - t.y));
    if (size > HAND) { if (t.role === 'wait') skipped.wide++; t.role = 'hand'; t.helped = true; clearTimeout(t.timer); return; }
    if (t.role === 'wait') {
      for (var j = 0; j < list.length && t.held.length < 60; j++) t.held.push(copy(list[j]));
      if (far > rem * .3 && penId === null) start(id);
    } else if (penId !== null && penId !== id && travel < rem && far > rem * .6 && !t.passed && f && t.y < f.ry - rem * 2) {
      // The hand landed first and was taken for the tip: it hardly moved, and this one
      // does, higher up. The other way round, a hand settling below the tip changes nothing.
      var hand = touches[penId];
      penId = null; finish();
      hand.role = 'hand'; hand.helped = true;
      t.x = e.clientX; t.y = e.clientY; t.t = e.timeStamp; t.held = [];
      start(id);
    } else if (t.role === 'hand' && !t.helped && penId === null && far > rem * 1.6 && Object.keys(touches).length === 1) {
      t.x = e.clientX; t.y = e.clientY; t.t = e.timeStamp; t.held = [];
      start(id); // one finger that rested first and then drew
    }
  }
  // Moves arrive sooner through the raw event, where the browser has it.
  pad.addEventListener(U.rawMove ? 'pointerrawupdate' : 'pointermove', onMove);
  function end(id) {
    var t = touches[id];
    if (!t) return;
    clearTimeout(t.timer);
    delete touches[id];
    if (id === penId) { penId = null; lastMove = 0; finish(); }
  }
  pad.addEventListener('pointerup', function (e) {
    var id = String(e.pointerId), t = touches[id];
    if (t && t.role === 'wait' && penId === null) { start(id); if (f) { press = Math.max(press, .5); queue(f.rx, f.ry, press); } } // a tap
    if (e.pointerType === 'pen') realPen = Date.now();
    end(id);
  });
  pad.addEventListener('pointercancel', function (e) { end(String(e.pointerId)); });
  function drop() { // the PC lifts everything by itself when the line breaks
    each(function (t, id) { clearTimeout(t.timer); });
    touches = {}; penId = null; f = null; out = []; wipe();
    aim = right = false;
    Array.prototype.forEach.call(document.querySelectorAll('.pkey.on'), function (k) { k.classList.remove('on'); });
    if (aimLocked) aimLocked = false;
  }

  // ---- keys ----
  var ICON = { 'ctrl+z': 'undo', 'ctrl+shift+z': 'redo', 'ctrl+y': 'redo', b: 'brush', e: 'rubber', space: 'hand', alt: 'dropper', shift: 'shift', aim: 'aim', 'right click': 'rclick', 'ctrl+0': 'fitscreen', 'ctrl+s': 'save' };
  var drawnKeys = '';
  function keys() {
    var now = JSON.stringify(set.keys);
    if (now === drawnKeys) return;
    drawnKeys = now;
    $('pk1').innerHTML = $('pk2').innerHTML = '';
    set.keys.forEach(function (k, i) {
      var b = make('button', 'pkey'), name = make('b'), what = k.keys.toLowerCase(), icon = ICON[what];
      b.type = 'button';
      name.textContent = k.label;
      if (icon) b.innerHTML = glyph(icon);
      else { var m = make('em'); m.textContent = k.keys.replace(/\s*\+\s*/g, ' '); if (m.textContent !== k.label) b.appendChild(m); }
      b.appendChild(name);
      if (!k.keys) { b.classList.add('none'); b.textContent = ''; }
      hold(b, what);
      $(i < 6 ? 'pk1' : 'pk2').appendChild(b);
      function hold(el, w) {
        var id = null, at = 0;
        function set1(on) {
          el.classList.toggle('on', on || (w === 'aim' && aimLocked));
          if (w === 'aim') {
            flush();
            // A quick tap keeps Aim on until the next tap; holding it works for as long as it is held.
            if (on) { at = Date.now(); aim = true; }
            else { aim = false; if (Date.now() - at < 250) aimLocked = !aimLocked; else aimLocked = false; el.classList.toggle('on', aimLocked); }
            if (!aiming()) wipe();
            if (f) { out.push(spot(f.sx, f.sy).concat(round(press))); flush(); }
          } else if (w === 'right click') right = on;
          else if (w) send({ key: i, on: on });
        }
        el.addEventListener('pointerdown', function (e) { if (id !== null || e.button > 0) return; id = e.pointerId; try { el.setPointerCapture(id); } catch (x) { } U.buzz('press'); set1(true); });
        ['pointerup', 'pointercancel'].forEach(function (t) { el.addEventListener(t, function (e) { if (e.pointerId === id) { id = null; set1(false); } }); });
      }
    });
  }

  // ---- ring ----
  var ring = $('ring'), ringId = null, ringAt = 0, ringLeft = 0, STEP = 18;
  var MODES = { brush: ['Brush', 'size'], zoom: ['Zoom', 'zoom'], scroll: ['Scroll', 'scroll'] };
  function angle(e) {
    var r = ring.getBoundingClientRect();
    return Math.atan2(e.clientY - r.top - r.height / 2, e.clientX - r.left - r.width / 2) * 180 / Math.PI;
  }
  function dot(a) { $('ringdot').style.transform = 'rotate(' + a + 'deg) translateX(4.85rem)'; }
  ring.addEventListener('pointerdown', function (e) {
    if (ringId !== null || $('ringmode').contains(e.target)) return;
    ringId = e.pointerId; ringAt = angle(e); ringLeft = 0;
    try { ring.setPointerCapture(ringId); } catch (x) { }
    ring.classList.add('on'); dot(ringAt);
  });
  ring.addEventListener('pointermove', function (e) {
    if (e.pointerId !== ringId) return;
    var a = angle(e), d = ((a - ringAt + 540) % 360) - 180;
    ringAt = a; ringLeft += d; dot(a);
    var n = ringLeft > 0 ? Math.floor(ringLeft / STEP) : Math.ceil(ringLeft / STEP);
    if (n) { ringLeft -= n * STEP; send({ ring: n }); U.buzz('notch'); }
  });
  ['pointerup', 'pointercancel'].forEach(function (t) {
    ring.addEventListener(t, function (e) { if (e.pointerId === ringId) { ringId = null; ring.classList.remove('on'); } });
  });

  // ---- buttons and settings ----
  function tap(el, run) {
    var id = null;
    el.addEventListener('pointerdown', function (e) {
      if (e.button > 0) return;
      id = e.pointerId; el.classList.add('down'); U.buzz('press');
      if (el.hasPointerCapture && el.hasPointerCapture(id)) el.releasePointerCapture(id);
    });
    ['pointerup', 'pointerleave', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function (e) { if (e.pointerId !== id) return; id = null; el.classList.remove('down'); if (t === 'pointerup') run(); });
    });
    el.addEventListener('keydown', function (e) { if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) { e.preventDefault(); run(); } });
  }
  tap($('ringmode'), function () { if (set) change({ ring: { brush: 'zoom', zoom: 'scroll', scroll: 'brush' }[set.ring] }); });
  tap($('drawback'), function () { close(); });
  tap($('dview'), function () { if (set) change({ view: !set.view }); });
  tap($('dwide'), function () { if (set) change({ wide: !set.wide }); });
  tap($('dset'), function () { if (set) sheet($('pensheet').hidden); });
  $('drawback').innerHTML = glyph('back') + 'Deck';

  function sheet(on) {
    $('pensheet').hidden = !on;
    $('dset').setAttribute('aria-pressed', on);
    if (on) rows();
  }
  function rows() {
    var box = $('pensheet');
    box.innerHTML = '';
    function row(name, note, key, options) {
      var r = make('div', 'prow'), l = make('span'), p = make('div', 'pick');
      l.textContent = name;
      if (note) { var s = make('small'); s.textContent = note; l.appendChild(s); }
      options.forEach(function (o) {
        var b = make('button');
        b.type = 'button'; b.textContent = o[1];
        b.setAttribute('aria-pressed', set[key] === o[0]);
        tap(b, function () { var c = {}; c[key] = o[0]; change(c); rows(); });
        p.appendChild(b);
      });
      r.appendChild(l); r.appendChild(p); box.appendChild(r);
    }
    var note = { speed: 'Slow strokes are thick, quick ones thin.', full: 'Every stroke has the same thickness.', touch: 'Press more firmly for a thicker line.' }[set.press];
    if (set.press === 'touch') measure();
    if (set.press === 'touch' && tips.length >= 40 && !range) note = 'This screen doesn’t report how firm a touch is, so every line looks the same. Choose By speed.';
    row('Line thickness', note, 'press', [['speed', 'By speed'], ['touch', 'By touch'], ['full', 'Even']]);
    row('Steady lines', 'Strong follows a little later.', 'steady', [[0, 'Off'], [1, 'Light'], [2, 'Strong']]);
    row('Rest my hand on the screen', 'Only a tip that moves or taps draws.', 'rest', [[true, 'On'], [false, 'Off']]);
    row('Windows sees a', 'Choose Mouse if a program ignores the pen.', 'mouse', [[false, 'Pen'], [true, 'Mouse']]);
    row('Keys', '', 'left', [[false, 'Left side'], [true, 'Right side']]);
    if (screens.length > 1) row('Draw on', '', 'screen', screens.slice(0, 3).map(function (s, i) { return [i ? s.id : '', s.name]; }));
  }
  function paint() {
    if (!set) return;
    root.classList.toggle('wide', set.wide);
    $('dview').setAttribute('aria-pressed', set.view);
    $('dwide').setAttribute('aria-pressed', set.wide);
    var m = MODES[set.ring] || MODES.brush;
    $('ringmode').innerHTML = glyph(m[1]) + '<b>' + m[0] + '</b>';
    keys();
  }

  function open() {
    if (isOpen) return;
    isOpen = true; hidden = false;
    $('deck').hidden = true; root.hidden = false;
    sheet(false); dot(-90); connect();
  }
  function close() {
    if (!isOpen) return;
    isOpen = false;
    drop();
    root.hidden = true; $('deck').hidden = false;
    clearTimeout(retry);
    if (ws) { var s = ws; ws = null; s.close(); }
    window.dispatchEvent(new Event('resize'));
  }
  // cover is called when the lock screen appears or leaves.
  function cover(on) {
    if (hidden === on) return;
    hidden = on;
    if (!isOpen) return;
    if (on && f) { finish(); }
    drop(); layout();
  }
  window.addEventListener('resize', function () { setTimeout(layout, 0); });
  if (navigator.maxTouchPoints > 0) $('drawopen').hidden = false; // not in a browser on the PC itself
  tap($('drawopen'), open);
  $('drawopen').innerHTML = glyph('pen') + '<b>Draw</b>';
  return { open: open, close: close, cover: cover };
})();
