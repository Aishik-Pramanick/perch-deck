/* The touchpad, and the keyboard below it. This screen works out what the fingers mean; the PC gets how far
   the pointer goes, clicks, and which keys are down. */
var Mouse = (function () {
  'use strict';
  var $ = U.$, make = U.make, toggle = U.toggle, pressable = U.pressable;
  var root = $('mouse'), pad = $('mpad'), isOpen = false, hidden = false, ws = null, retry = null;

  function send(m) { if (ws && ws.readyState === 1) { ws.send(JSON.stringify(m)); told = Date.now(); } }
  function connect() {
    clearTimeout(retry);
    if (!isOpen || hidden) return;
    var s = ws = new WebSocket('ws://' + location.host + '/pad');
    s.onmessage = function (e) { var m = JSON.parse(e.data); if (s === ws && m.error) U.toast(m.error, 5000, 'warn'); };
    s.onclose = function () { if (s === ws) { ws = null; letGo(); if (isOpen) retry = setTimeout(connect, 700); } };
  }
  var told = 0;
  setInterval(function () { // while something is held, the PC wants to hear that the tablet is still there
    if (ws && Date.now() - told > 600 && (count || clicking || dragging || pressed('mbuttons') || Object.keys(down).length || armed.length)) send({ still: true });
  }, 350);
  function pressed(id) { return !!$(id).querySelector('.on'); }

  // ---- the touchpad ----
  // A tap holds the button down for a moment, so that a finger that comes right back can drag with it. That
  // is how laptops do it: tap, then tap and pull.
  var SLOP = 7, TAP = 230, AGAIN = 190;
  var fingers = {}, count = 0, most = 0, began = 0, mode = '', from = null, clicking = null, dragging = false, last = 0, rolling = 0, flick = null;
  var speed = +(U.memo('padspeed') || 50);
  function gain() { return .55 * Math.pow(5, speed / 100); }
  function list() { return Object.keys(fingers).map(function (k) { return fingers[k]; }); }
  function middle() {
    var l = list(), x = 0, y = 0, d = 0;
    l.forEach(function (f) { x += f.x; y += f.y; });
    if (l.length > 1) d = Math.sqrt(Math.pow(l[0].x - l[1].x, 2) + Math.pow(l[0].y - l[1].y, 2));
    return { x: x / l.length, y: y / l.length, d: d };
  }
  function unclick() { if (clicking) { clearTimeout(clicking); clicking = null; send({ b: 'left', on: false }); } }
  function tap() { send({ b: 'left', on: true }); clicking = setTimeout(unclick, AGAIN); }
  function stopRoll() { if (rolling) { cancelAnimationFrame(rolling); rolling = 0; } }

  // Without this, the browser holds back the first millimetres of every touch.
  pad.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
  pad.addEventListener('pointerdown', function (e) {
    if (e.button > 0) return;
    e.preventDefault(); stopRoll();
    try { pad.setPointerCapture(e.pointerId); } catch (x) { }
    var f = fingers[e.pointerId] = { x: e.clientX, y: e.clientY, el: make('i') };
    glow(f); pad.appendChild(f.el);
    count++;
    toggle(root, 'used', true);
    if (count === 1) {
      most = 1; began = Date.now(); mode = ''; flick = null;
      if (clicking) { clearTimeout(clicking); clicking = null; dragging = true; } // right after a tap: this one drags
    } else {
      most = Math.max(most, count);
      if (mode === 'move' && count === 2) began = 0; // the hand came down late, so it is no tap
      mode = '';
    }
    from = middle(); last = e.timeStamp;
  });
  function glow(f) { f.el.style.transform = 'translate(' + (f.x - pad.offsetLeft - root.firstElementChild.offsetLeft) + 'px,' + (f.y - pad.offsetTop) + 'px)'; }
  pad.addEventListener('pointermove', function (e) {
    var f = fingers[e.pointerId];
    if (!f) return;
    var dx = e.clientX - f.x, dy = e.clientY - f.y;
    if (!dx && !dy) return;
    f.x = e.clientX; f.y = e.clientY; glow(f);
    var now = middle(), gx = now.x - from.x, gy = now.y - from.y, ms = Math.max(4, e.timeStamp - last);
    last = e.timeStamp;
    if (!mode) {
      if (count === 1) { if (Math.abs(gx) + Math.abs(gy) < SLOP) return; mode = 'move'; dx = dy = 0; }
      else if (count === 2) {
        var apart = Math.abs(now.d - from.d), way = Math.abs(gx) + Math.abs(gy);
        if (apart > 34 && apart > way * 1.4) { mode = 'zoom'; from = now; return; }
        if (way > 9) { mode = 'roll'; from = now; }
        return;
      } else { if (count === 3 && Math.abs(gx) + Math.abs(gy) > 70) { mode = 'three'; three(gx, gy); } return; }
    }
    if (mode === 'move' && count === 1) {
      var v = Math.sqrt(dx * dx + dy * dy) / ms, k = gain() * (.75 + Math.min(2, v * 1.15));
      if (dx || dy) send({ m: [Math.round(dx * k * 100) / 100, Math.round(dy * k * 100) / 100] });
    } else if (mode === 'roll') {
      from = now;
      roll(gx, gy);
      if (!flick) flick = [];
      flick.push([e.timeStamp, gx, gy]); if (flick.length > 12) flick.shift();
    } else if (mode === 'zoom') {
      if (Math.abs(now.d - from.d) > 4) { send({ z: Math.round((now.d - from.d) / 45 * 1000) / 1000 }); from = now; }
    }
  });
  function roll(x, y) { send({ w: [Math.round(-x / 34 * 1000) / 1000, Math.round(-y / 34 * 1000) / 1000] }); }
  ['pointerup', 'pointercancel'].forEach(function (t) {
    pad.addEventListener(t, function (e) {
      var f = fingers[e.pointerId];
      if (!f) return;
      delete fingers[e.pointerId]; pad.removeChild(f.el); count--;
      if (count) { from = middle(); if (mode !== 'three') mode = mode === 'move' ? '' : mode; return; }
      var short = Date.now() - began < TAP && !mode && t === 'pointerup';
      if (dragging) {
        dragging = false; send({ b: 'left', on: false });
        if (short && most === 1) tap(); // two taps are a double click
      } else if (short && most === 1) tap();
      else if (short && most === 2) send({ c: 'right' });
      else if (short && most === 3) send({ c: 'middle' });
      else if (mode === 'roll' && t === 'pointerup') coast(e.timeStamp);
      mode = '';
    });
  });
  // A flick with two fingers rolls on for a moment, as pages do on a phone.
  function coast(now) {
    var l = (flick || []).filter(function (p) { return now - p[0] < 90; }), x = 0, y = 0;
    if (l.length < 2) return;
    l.forEach(function (p) { x += p[1]; y += p[2]; });
    var ms = Math.max(16, now - l[0][0]); x = x / ms * 16; y = y / ms * 16; // pixels for each picture
    if (Math.abs(x) + Math.abs(y) < 6) return;
    if (Math.abs(x) < Math.abs(y) / 2) x = 0; else if (Math.abs(y) < Math.abs(x) / 2) y = 0;
    rolling = requestAnimationFrame(function go() {
      x *= .945; y *= .945;
      if (Math.abs(x) + Math.abs(y) < .6 || !isOpen) { rolling = 0; return; }
      roll(x, y); rolling = requestAnimationFrame(go);
    });
  }
  function three(x, y) {
    var keys = Math.abs(x) > Math.abs(y) ? ['alt', 'Tab'] : y < 0 ? ['win', 'Tab'] : ['win', 'd'];
    keys.forEach(function (k) { send({ k: k, on: true }); });
    keys.reverse().forEach(function (k) { send({ k: k, on: false }); });
  }
  function letGo() {
    stopRoll(); clearTimeout(clicking); clicking = null; dragging = false; count = 0; mode = '';
    list().forEach(function (f) { if (f.el.parentNode) pad.removeChild(f.el); }); fingers = {};
    ['mleft', 'mright'].forEach(function (id) { toggle($(id), 'on', false); });
    for (var id in down) { clearInterval(down[id].again); toggle(down[id].el, 'on', false); }
    down = {}; armed = []; paintKeys();
  }

  // The two buttons stay pressed for as long as a finger is on them, so another one can drag.
  [['mleft', 'left', 'Left click'], ['mright', 'right', 'Right click']].forEach(function (b) {
    var el = $(b[0]), id = null;
    el.textContent = b[2];
    el.addEventListener('touchstart', function (e) { if (e.cancelable) e.preventDefault(); }, { passive: false });
    el.addEventListener('pointerdown', function (e) {
      if (id !== null || e.button > 0) return;
      id = e.pointerId; try { el.setPointerCapture(id); } catch (x) { }
      unclick(); toggle(el, 'on', true); send({ b: b[1], on: true });
    });
    ['pointerup', 'pointercancel'].forEach(function (t) {
      el.addEventListener(t, function (e) { if (e.pointerId !== id) return; id = null; toggle(el, 'on', false); send({ b: b[1], on: false }); });
    });
  });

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
      toggle(el, 'on', true);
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
    toggle(root, 'typing', on); $('mkeyson').setAttribute('aria-pressed', on);
    if (!quiet) U.memo('padkeys', on ? '1' : '0');
  }

  // ---- the bar ----
  $('mback').innerHTML = glyph('back') + '<b>Deck</b>';
  pressable($('mback'), close);
  $('mkeyson').innerHTML = glyph('screenkeys') + '<b>Keyboard</b>';
  pressable($('mkeyson'), function () { keyboard(!root.classList.contains('typing')); });
  $('mclips').innerHTML = glyph('showclips') + '<b>Copied</b>';
  pressable($('mclips'), function () { Clips.open(); });
  var bar = U.slider($('mspeed'), function () { return speed; }, function (v) { speed = U.limit(v); bar.show(speed); clearTimeout(keep); keep = setTimeout(function () { U.memo('padspeed', String(speed)); }, 600); }), keep;
  bar.show(speed);
  Array.prototype.forEach.call(document.querySelectorAll('#mhow i'), function (i) { i.innerHTML = glyph(i.dataset.g); });

  function open() {
    if (isOpen) return;
    isOpen = true; hidden = false;
    $('deck').hidden = true; root.hidden = false; toggle(root, 'used', false);
    keyboard(U.memo('padkeys') === '1', true);
    connect();
  }
  function close() {
    if (!isOpen) return;
    disarm(); unclick(); letGo();
    isOpen = false; clearTimeout(retry);
    if (ws) { var s = ws; ws = null; s.close(); }
    root.hidden = true; $('deck').hidden = false;
    window.dispatchEvent(new Event('resize'));
  }
  function cover(on) { // the lock screen appears or leaves
    if (hidden === on) return;
    hidden = on;
    if (!isOpen) return;
    letGo();
    if (on) { if (ws) { var s = ws; ws = null; s.close(); } } else connect();
  }
  $('mouseopen').innerHTML = glyph('showpad') + '<b>Touchpad</b>';
  pressable($('mouseopen'), open);
  if (navigator.maxTouchPoints > 0) $('mouseopen').hidden = false; // the PC itself has a mouse
  return { open: open, close: close, cover: cover };
})();
