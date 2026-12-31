/* The PC's screen on the tablet. Touches go to Windows as touches, with every finger, and pictures of what
   changed come back. */
var Screen = (function () {
  'use strict';
  var $ = U.$, make = U.make, toggle = U.toggle;
  var root = $('view'), pad = $('viewpad'), cv = $('viewpic'), g = cv.getContext('2d', { alpha: false });
  var isOpen = false, hidden = false, ws = null, retry = null, all = [], screen = { w: 16, h: 9 };
  var area = [0, 0, 1, 1], gen = 0, areas = {}, rect = null, last = [.5, .5];

  function send(m) { if (ws && ws.readyState === 1) ws.send(JSON.stringify(m)); }
  function connect() {
    clearTimeout(retry);
    if (!isOpen || hidden) return;
    var s = ws = new WebSocket('ws://' + location.host + '/screen');
    s.binaryType = 'arraybuffer';
    s.onopen = function () { chain = Promise.resolve(); if (rect) ask(); };
    s.onmessage = function (e) {
      if (s !== ws) return;
      if (typeof e.data !== 'string') { picture(e.data, s); return; }
      var m = JSON.parse(e.data);
      if (m.error) { U.toast(m.error); return; }
      var other = m.screen.id !== screen.id || m.screen.w !== screen.w || m.screen.h !== screen.h;
      all = m.screens || []; screen = m.screen;
      buttons();
      if (other) { area = [0, 0, 1, 1]; layout(); }
    };
    s.onclose = function () { if (s === ws) { ws = null; letGo(); if (isOpen) retry = setTimeout(connect, 700); } };
  }

  // ---- the picture ----
  function layout() {
    if (!isOpen) return;
    var dpr = window.devicePixelRatio || 1, W = pad.clientWidth, H = pad.clientHeight;
    var w = Math.min(W, Math.floor(H * screen.w / screen.h)), h = Math.min(H, Math.round(w * screen.h / screen.w));
    cv.style.width = w + 'px'; cv.style.height = h + 'px';
    cv.width = Math.round(w * dpr); cv.height = Math.round(h * dpr); // this also clears it
    rect = cv.getBoundingClientRect();
    ask();
  }
  function ask() {
    gen = (gen + 1) % 60000; areas[gen] = area.slice(); delete areas[(gen + 60000 - 40) % 60000];
    send({ size: [cv.width, cv.height], area: area, gen: gen });
    zoomed();
  }
  // Pictures may finish decoding in any order, so they are drawn one after another.
  var chain = Promise.resolve();
  function picture(buf, s) {
    var v = new DataView(buf), n = v.getUint16(0), x = v.getUint16(2), y = v.getUint16(4), w = v.getUint16(6), h = v.getUint16(8), was = areas[n];
    var ready = createImageBitmap(new Blob([new Uint8Array(buf, 10)], { type: 'image/jpeg' }));
    chain = chain.then(function () { return ready; }).then(function (img) {
      if (was && was[2] === area[2]) g.drawImage(img, x + (was[0] - area[0]) / area[2] * cv.width, y + (was[1] - area[1]) / area[3] * cv.height, w, h);
      img.close();
    }).catch(function () { }).then(function () { if (s === ws) send({ got: true }); });
  }

  // ---- fingers ----
  var fingers = {}, sent = 0;
  function at(e) {
    var x = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width)), y = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
    return [Math.round((area[0] + x * area[2]) * 1e5) / 1e5, Math.round((area[1] + y * area[3]) * 1e5) / 1e5];
  }
  function touch(f, what) { sent = Date.now(); send({ t: [[f.id, what, f.p[0], f.p[1]]] }); }
  function ring(f, e) { f.el.style.transform = 'translate(' + (e.clientX - pad.offsetLeft) + 'px,' + (e.clientY - pad.offsetTop) + 'px)'; }
  // Without this, the browser holds back the first millimetres of every touch.
  pad.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
  var count = 0;
  pad.addEventListener('pointerdown', function (e) {
    if (!rect || e.button > 0 || e.clientY > rect.bottom || e.clientX < rect.left || e.clientX > rect.right) return;
    e.preventDefault();
    try { pad.setPointerCapture(e.pointerId); } catch (x) { }
    var f = fingers[e.pointerId] = { id: count = (count + 1) % 1000, p: at(e), el: make('i') };
    last = f.p;
    ring(f, e); pad.appendChild(f.el);
    touch(f, 0);
  });
  pad.addEventListener('pointermove', function (e) {
    var f = fingers[e.pointerId];
    if (!f) return;
    var p = at(e);
    if (p[0] === f.p[0] && p[1] === f.p[1]) return;
    f.p = p; ring(f, e); touch(f, 1);
  });
  ['pointerup', 'pointercancel'].forEach(function (t) {
    pad.addEventListener(t, function (e) {
      var f = fingers[e.pointerId];
      if (!f) return;
      if (t === 'pointerup') f.p = at(e);
      last = f.p; delete fingers[e.pointerId]; pad.removeChild(f.el); touch(f, 2);
    });
  });
  setInterval(function () { // fingers that lie still have to be repeated, or the PC lifts them
    if (Date.now() - sent < 180) return;
    var t = Object.keys(fingers).map(function (k) { return [fingers[k].id, 1, fingers[k].p[0], fingers[k].p[1]]; });
    if (t.length) { sent = Date.now(); send({ t: t }); }
  }, 100);
  function letGo() { for (var k in fingers) { pad.removeChild(fingers[k].el); delete fingers[k]; } }

  // ---- the bar ----
  function buttons() {
    var box = $('viewscreens');
    box.innerHTML = '';
    if (all.length > 1) all.forEach(function (s) {
      var b = make('button');
      b.type = 'button'; b.textContent = s.name; b.setAttribute('aria-pressed', s.id === screen.id);
      U.pressable(b, function () { if (s.id !== screen.id) { letGo(); send({ screen: s.id }); } });
      box.appendChild(b);
    });
    $('viewmap').style.width = 2.5 * Math.min(2.4, screen.w / screen.h) + 'rem';
  }
  function zoomed() {
    var on = area[2] < 1, m = $('viewmap');
    m.hidden = !on;
    $('viewzoom').setAttribute('aria-pressed', on);
    if (on) { var i = m.firstElementChild.style; i.left = area[0] * 100 + '%'; i.top = area[1] * 100 + '%'; i.width = area[2] * 100 + '%'; i.height = area[3] * 100 + '%'; }
  }
  function show(x, y) { // moves the enlarged part, with this point in its middle
    var k = area[2], a = [Math.max(0, Math.min(1 - k, x - k / 2)), Math.max(0, Math.min(1 - k, y - k / 2)), k, k];
    if (a[0] === area[0] && a[1] === area[1]) return;
    // what is known already moves along at once
    g.drawImage(cv, (area[0] - a[0]) / k * cv.width, (area[1] - a[1]) / k * cv.height);
    area = a; ask();
  }
  U.pressable($('viewzoom'), function () {
    letGo();
    if (area[2] < 1) area = [0, 0, 1, 1];
    else {
      area = [Math.max(0, Math.min(.5, last[0] - .25)), Math.max(0, Math.min(.5, last[1] - .25)), .5, .5];
      U.toast('Slide the small frame at the top to see another part.', 3200);
    }
    g.drawImage(cv, 0, 0); ask();
  });
  (function () {
    var m = $('viewmap'), id = null, due = null, to = null;
    function move(e) {
      var r = m.getBoundingClientRect();
      to = [(e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height];
      if (!due) due = setTimeout(function () { due = null; if (area[2] < 1) show(to[0], to[1]); }, 40);
    }
    m.addEventListener('pointerdown', function (e) { id = e.pointerId; try { m.setPointerCapture(id); } catch (x) { } move(e); });
    m.addEventListener('pointermove', function (e) { if (e.pointerId === id) move(e); });
    ['pointerup', 'pointercancel'].forEach(function (t) { m.addEventListener(t, function (e) { if (e.pointerId === id) id = null; }); });
  })();

  function open() {
    if (isOpen) return;
    isOpen = true; hidden = false; area = [0, 0, 1, 1]; last = [.5, .5]; screen = { w: 16, h: 9 };
    $('deck').hidden = true; root.hidden = false;
    layout(); connect();
  }
  function close() {
    if (!isOpen) return;
    isOpen = false; clearTimeout(retry); letGo();
    if (ws) { var s = ws; ws = null; s.close(); }
    root.hidden = true; $('deck').hidden = false;
    window.dispatchEvent(new Event('resize'));
  }
  function cover(on) { // the lock screen appears or leaves
    if (hidden === on) return;
    hidden = on;
    if (!isOpen) return;
    letGo();
    if (on) { if (ws) { var s = ws; ws = null; s.close(); } g.fillStyle = '#000'; g.fillRect(0, 0, cv.width, cv.height); }
    else connect();
  }
  window.addEventListener('resize', function () { setTimeout(layout, 0); });
  $('viewback').innerHTML = glyph('back');
  U.pressable($('viewback'), close);
  $('viewzoom').innerHTML = glyph('zoom') + '<b>Zoom</b>';
  $('viewopen').innerHTML = glyph('desktop') + '<b>PC screen</b>';
  U.pressable($('viewopen'), open);
  if (navigator.maxTouchPoints > 0) $('viewopen').hidden = false; // the PC itself needs no picture of its screen
  return { open: open, close: close, cover: cover };
})();
