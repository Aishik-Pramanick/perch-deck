/* The touchpad, and the keyboard below it. The PC works out what the fingers mean. This page only shows the
   place, and the app around it tells the PC about every touch there. In a plain browser the page does that itself. */
var Mouse = (function () {
  'use strict';
  var $ = U.$, make = U.make, toggle = U.toggle, pressable = U.pressable;
  var root = $('mouse'), field = $('mfield'), isOpen = false, hidden = false, ws = null, retry = null, told = 0;
  var app = window.DeckApp && DeckApp.pad ? DeckApp : null;

  function send(m) { if (ws && ws.readyState === 1) { ws.send(JSON.stringify(m)); told = Date.now(); } }
  function connect() {
    clearTimeout(retry);
    if (!isOpen || hidden) return;
    var s = ws = new WebSocket('ws://' + location.host + '/pad');
    s.onopen = function () { if (s === ws) place(); };
    s.onmessage = function (e) { var m = JSON.parse(e.data); if (s === ws && m.error) U.toast(m.error, 5000, 'warn'); };
    s.onclose = function () { if (s === ws) { ws = null; letGo(); if (isOpen) retry = setTimeout(connect, 700); } };
  }
  setInterval(function () { // while something is held, the PC wants to hear that the tablet is still there
    if (ws && Date.now() - told > 600 && (Object.keys(fingers).length || Object.keys(down).length || armed.length)) send({ still: true });
  }, 350);

  // ---- the touchpad ----
  // Where it is, for the PC and for the app. Nothing may lie on top of it, or the app would take its touches.
  function place() {
    if (!isOpen) { if (app) app.pad(''); return; }
    var f = field.getBoundingClientRect(), shape = { w: f.width, h: f.height, left: part('mleft'), right: part('mright') };
    function part(id) { var r = $(id).getBoundingClientRect(); return [r.left - f.left, r.top - f.top, r.width, r.height]; }
    send({ shape: shape });
    if (!app) return;
    var free = !hidden && $('isleback').hidden && $('clipback').hidden && $('feelback').hidden;
    app.pad(free ? JSON.stringify({ x: f.left / innerWidth, y: f.top / innerHeight, w: f.width / innerWidth, h: f.height / innerHeight, shape: shape }) : '');
  }
  var watcher = new MutationObserver(function () { if (isOpen) place(); });
  ['isleback', 'clipback', 'feelback'].forEach(function (id) { watcher.observe($(id), { attributes: true, attributeFilter: ['hidden'] }); });
  window.addEventListener('resize', function () { if (isOpen) setTimeout(place, 0); });

  // The slower way, for touches that the app doesn't take.
  var fingers = {}, x0 = 0, y0 = 0;
  function note(e) { fingers[e.pointerId] = [e.pointerId, e.clientX - x0, e.clientY - y0, e.pressure, Math.max(e.width, e.height)]; }
  function tell(e, gone) {
    var t = e.timeStamp;
    send({ f: Object.keys(fingers).map(function (k) { return fingers[k]; }), t: Math.round(t * 10) / 10, a: Math.max(0, Math.round((performance.now() - t) * 10) / 10), x: !!gone });
  }
  // Without this, the browser holds back the first millimetres of every touch.
  field.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
  field.addEventListener('pointerdown', function (e) {
    if (e.button > 0) return;
    e.preventDefault();
    try { field.setPointerCapture(e.pointerId); } catch (x) { }
    if (!Object.keys(fingers).length) { var r = field.getBoundingClientRect(); x0 = r.left; y0 = r.top; }
    note(e); tell(e);
  });
  field.addEventListener(U.rawMove ? 'pointerrawupdate' : 'pointermove', function (e) { if (fingers[e.pointerId]) { note(e); tell(e); } });
  ['pointerup', 'pointercancel'].forEach(function (t) {
    field.addEventListener(t, function (e) { if (fingers[e.pointerId]) { delete fingers[e.pointerId]; tell(e, t === 'pointercancel'); } });
  });
  function letGo() {
    fingers = {};
    for (var id in down) { clearInterval(down[id].again); toggle(down[id].el, 'on', false); }
    down = {}; armed = []; paintKeys();
  }

  // ---- how it feels ----
  function choice(title, about, names, get, set) {
    var row = make('div', 'mrow2'), h = make('b'), p = make('p'), seg = make('div', 'mseg');
    h.textContent = title; p.textContent = about;
    var all = names.map(function (n, i) {
      var b = make('button'); b.type = 'button'; b.textContent = n; seg.appendChild(b);
      b.addEventListener('pointerdown', function () { set(i); paint(); U.buzz('press'); }); // so that the finger feels what it chose
      return b;
    });
    function paint() { var v = get(); all.forEach(function (b, i) { b.setAttribute('aria-pressed', i === v); }); }
    row.appendChild(h); row.appendChild(p); row.appendChild(seg); row.paint = paint; paint();
    return row;
  }
  function buildFeel() {
    var box = $('feellist'); box.innerHTML = '';
    if (U.shakes()) {
      var level = U.shakeLevel(), strong = level > 0 ? level : 6;
      var row = choice('Vibration', 'Slide for more or less. “Tablet’s own” feels like its Home and Back keys.', ['Off', 'Tablet’s own', ''], function () { var v = U.shakeLevel(); return v === U.OWN ? 1 : v ? 2 : 0; }, function (i) { U.shakeLevel([0, U.OWN, strong][i]); show(); });
      var line = make('div', 'mtry'), key = make('button'), bar = make('div', 'bar'), at = strong * 10; key.type = 'button'; key.textContent = 'Try a button'; bar.appendChild(make('i')); bar.setAttribute('aria-label', 'Strength');
      pressable(key, function () { });
      var slide = U.slider(bar, function () { return at; }, function (v) {
        at = Math.max(10, U.limit(v)); slide.show(at);
        var n = Math.floor(at / 10); if (n !== strong || U.shakeLevel() !== n) { strong = n; U.shakeLevel(n); show(); row.paint(); }
      }, 'press');
      var show = function () { row.querySelector('.mseg').lastChild.textContent = 'Strength ' + strong; toggle(bar, 'dim', U.shakeLevel() < 1); };
      slide.show(at); show();
      line.appendChild(key); line.appendChild(bar); row.appendChild(line); box.appendChild(row);
    }
    box.appendChild(choice('Tap to click', 'When it is off, only the two buttons click.' + (U.shakes() ? ' A tap can only vibrate after the finger has left.' : ''), U.shakes() ? ['Off', 'On', 'With vibration'] : ['Off', 'On'], function () { return { 0: 0, 2: 2 }[U.memo('padtap')] === undefined ? 1 : +U.memo('padtap'); }, function (i) { U.memo('padtap', String(i)); }));
    var g = make('div', 'mrow2 mhow');
    [['tap1', 'One finger', 'moves the pointer.'], ['tapdrag', 'Tap, then drag', 'marks text or moves a window. So does holding “Left click”.'], ['tap2', 'Two fingers', 'scroll and zoom. A tap is a right-click.'], ['tap3', 'Three fingers', 'up show all windows, down the desktop, sideways the last app.']].forEach(function (x) {
      var p = make('p'); p.innerHTML = glyph(x[0]) + '<span><b></b> </span>'; p.querySelector('b').textContent = x[1]; p.lastChild.appendChild(document.createTextNode(x[2])); g.appendChild(p);
    });
    box.appendChild(g);
  }
  var feels = false;
  function feel(on) {
    if (on === feels) return;
    feels = on; U.busy(280);
    if (on) { buildFeel(); $('mfeel').hidden = false; $('mfeel').offsetWidth; }
    toggle($('mfeel'), 'open', on); $('feelback').hidden = !on;
    if (!on) setTimeout(function () { if (!feels) $('mfeel').hidden = true; }, 260);
  }
  $('mfeelon').innerHTML = glyph('mixer') + '<b>Feel</b>';
  pressable($('mfeelon'), function () { feel(true); });
  $('feelclose').innerHTML = glyph('x');
  pressable($('feelclose'), function () { feel(false); }); pressable($('feelback'), function () { feel(false); });

  // ---- the keyboard ----
  // Each row: what a key says, how wide it is, and what it says with Shift. Fifteen units fill a row.
  var ROWS = [
    [['Esc', 1.5]].concat([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12].map(function (n) { return ['F' + n, 1]; }), [['Delete', 1.5, '', 'Del']]),
    '`~ 1! 2@ 3# 4$ 5% 6^ 7& 8* 9( 0) -_ =+'.split(' ').map(two).concat([['Backspace', 2, '', '', 'erase']]),
    [['Tab', 1.5]].concat('qwertyuiop'.split('').map(one), [two('[{'), two(']}'), ['\\', 1.5, '|']]),
    [['caps', 1.75, '', 'Caps']].concat('asdfghjkl'.split('').map(one), [two(';:'), two('\'"'), ['Enter', 2.25, '', '', 'newline']]),
    [['shift', 2, '', '', 'shift']].concat('zxcvbnm'.split('').map(one), [two(',<'), two('.>'), two('/?'), ['shift', 1, '', '', 'shift'], ['Up', 1, '', '', 'arrowup'], ['PageUp', 1, '', 'PgUp']]),
    [['ctrl', 1.25, '', 'Ctrl'], ['win', 1.25, '', '', 'winkey'], ['alt', 1.25, '', 'Alt'], ['Space', 5.25, '', ' '], ['Home', 1], ['End', 1], ['PageDown', 1, '', 'PgDn'], ['Left', 1, '', '', 'arrowleft'], ['Down', 1, '', '', 'arrowdown'], ['Right', 1, '', '', 'arrowright']]
  ];
  function one(c) { return [c, 1, c.toUpperCase()]; }
  function two(s) { return [s.charAt(0), 1, s.charAt(1)]; }
  var NAMES = { erase: 'Backspace', newline: 'Enter', shift: 'Shift', arrowup: 'Up', arrowdown: 'Down', arrowleft: 'Left', arrowright: 'Right', winkey: 'Windows key' };
  var STICKY = ['shift', 'ctrl', 'alt'], built = null, caps = false, down = {}, armed = [], armEnd;
  function build() {
    var box = $('mboard'); built = [];
    ROWS.forEach(function (row, r) {
      var at = 0, line = make('div', r ? 'mrow' : 'mrow small');
      row.forEach(function (k) {
        var el = make('button', 'mk'), named = k[0].length > 1, key = { el: el, name: k[0], up: k[2] || '', text: null, over: null };
        el.type = 'button'; el.style.left = at / 15 * 100 + '%'; el.style.width = k[1] / 15 * 100 + '%'; at += k[1];
        if (k[4]) { el.innerHTML = glyph(k[4]); el.setAttribute('aria-label', NAMES[k[4]]); }
        else if (named) { el.textContent = k[3] || k[0]; }
        else {
          key.text = make('b'); el.appendChild(key.text);
          if (k[2] && k[2] !== k[0].toUpperCase()) { key.over = make('small'); el.appendChild(key.over); }
        }
        if (named && k[0] !== 'Space') el.className += ' side';
        if (!r) el.className += ' fn';
        hold(key); line.appendChild(el); built.push(key);
      });
      box.appendChild(line);
    });
    paintKeys();
  }
  function shifted() { return armed.indexOf('shift') >= 0 || Object.keys(down).some(function (d) { return down[d].sent === 'shift'; }); }
  function letter(k) { return k.name.length === 1 && k.up === k.name.toUpperCase() && k.up !== k.name; }
  function says(k) { return k.name.length > 1 ? k.name : letter(k) ? (shifted() !== caps ? k.up : k.name) : shifted() && k.up ? k.up : k.name; }
  function paintKeys() {
    if (!built) return;
    var up = shifted();
    built.forEach(function (k) {
      if (k.text) { U.text(k.text, says(k)); if (k.over) U.text(k.over, up ? k.name : k.up); }
      else if (STICKY.indexOf(k.name) >= 0) toggle(k.el, 'lit', armed.indexOf(k.name) >= 0);
      else if (k.name === 'caps') toggle(k.el, 'lit', caps);
    });
  }
  function disarm() {
    clearTimeout(armEnd);
    if (!armed.length) return;
    armed.forEach(function (n) { send({ k: n, on: false }); });
    armed = []; paintKeys();
  }
  // Shift, Ctrl and Alt can be held like on a real keyboard. A short tap keeps them for the next key.
  function hold(k) {
    var el = k.el, sticky = STICKY.indexOf(k.name) >= 0;
    el.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
    el.addEventListener('pointerdown', function (e) {
      if (e.button > 0 || el.held) return;
      el.held = true; try { el.setPointerCapture(e.pointerId); } catch (x) { }
      toggle(el, 'on', true); U.buzz('key');
      if (k.name === 'caps') { caps = !caps; paintKeys(); return; }
      var d = down[e.pointerId] = { el: el, sent: says(k), at: Date.now(), used: false };
      clearTimeout(armEnd);
      for (var o in down) if (o !== String(e.pointerId)) down[o].used = true; // Shift is held while this one is pressed
      if (sticky && armed.indexOf(k.name) >= 0) { d.off = true; return; } // a second tap takes it back
      send({ k: d.sent, on: true });
      if (sticky) { paintKeys(); return; }
      d.wait = setTimeout(function () { d.again = setInterval(function () { send({ k: d.sent, on: true }); }, 45); }, 430);
    });
    ['pointerup', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function (e) {
        el.held = false; toggle(el, 'on', false);
        var d = down[e.pointerId];
        if (!d) return;
        clearTimeout(d.wait); clearInterval(d.again); delete down[e.pointerId];
        if (sticky && d.off) { armed.splice(armed.indexOf(k.name), 1); send({ k: d.sent, on: false }); paintKeys(); return; }
        if (sticky && !d.used && Date.now() - d.at < 400 && t === 'pointerup') { armed.push(k.name); armEnd = setTimeout(disarm, 5000); paintKeys(); return; }
        send({ k: d.sent, on: false });
        if (!sticky) disarm();
        paintKeys();
      });
    });
  }
  function keyboard(on, quiet) {
    if (on && !built) build();
    if (!on) disarm();
    toggle(root, 'typing', on); if (isOpen) place(); $('mkeyson').setAttribute('aria-pressed', on);
    if (!quiet) U.memo('padkeys', on ? '1' : '0');
  }

  // ---- the bar ----
  $('mback').innerHTML = glyph('back') + '<b>Deck</b>';
  pressable($('mback'), close);
  $('mkeyson').innerHTML = glyph('screenkeys') + '<b>Keyboard</b>';
  pressable($('mkeyson'), function () { keyboard(!root.classList.contains('typing')); });
  $('mclips').innerHTML = glyph('showclips') + '<b>Copied</b>';
  pressable($('mclips'), function () { Clips.open(); });
  var speed = +(U.memo('padspeed') || 50), keep;
  var bar = U.slider($('mspeed'), function () { return speed; }, function (v) { speed = U.limit(v); bar.show(speed); clearTimeout(keep); keep = setTimeout(function () { U.memo('padspeed', String(speed)); }, 200); });
  bar.show(speed);
  $('mleft').textContent = 'Left click'; $('mright').textContent = 'Right click';

  function open() {
    if (isOpen) return;
    isOpen = true; hidden = false;
    if (window.DeckApp && DeckApp.quick) DeckApp.quick(true); // Android then hands over each touch at once
    $('deck').hidden = true; root.hidden = false;
    keyboard(U.memo('padkeys') === '1', true);
    connect(); place();
  }
  function close() {
    if (!isOpen) return;
    disarm(); letGo(); feel(false);
    if (window.DeckApp && DeckApp.quick) DeckApp.quick(false);
    isOpen = false; clearTimeout(retry); place();
    if (ws) { var s = ws; ws = null; s.close(); }
    root.hidden = true; $('deck').hidden = false;
    window.dispatchEvent(new Event('resize'));
  }
  function cover(on) { // the lock screen appears or leaves
    if (hidden === on) return;
    hidden = on;
    if (!isOpen) return;
    letGo(); place();
    if (on) { if (ws) { var s = ws; ws = null; s.close(); } } else connect();
  }
  if (window.DeckApp && DeckApp.quick) DeckApp.quick(false); // a page that went away can't say so
  if (app) app.pad('');
  $('mouseopen').innerHTML = glyph('showpad') + '<b>Touchpad</b>';
  pressable($('mouseopen'), open);
  if (navigator.maxTouchPoints > 0) $('mouseopen').hidden = false; // the PC itself has a mouse
  return { open: open, close: close, cover: cover };
})();
