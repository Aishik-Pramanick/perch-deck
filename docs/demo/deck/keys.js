/* The keys: pages of apps that swipe like on a phone, the small keys below them, and the drawer with every app. */
var Keys = (function () {
  'use strict';
  var $ = U.$, text = U.text, toggle = U.toggle, make = U.make, pressable = U.pressable;
  var PER = 18, SMALL = 12, MAX = 9; // keys on a page, small keys, pages
  // Each place holds a key the PC knows by its number, an app from the drawer, or nothing.
  var top = [], rev = 0, waiting = null, before = '', editing = false, page = 0;
  var frame = $('pages'), pages = $('track'), dots = $('dots');
  // A ready-made page for the app in front. It stands behind the own pages and leaves with its app.
  var kits = {}, kit = '', leaves = null;

  // ---- drawing them ----
  var mic = null, micKeys = [];
  // All icons come in one picture, in the size they are shown at. One small file is unpacked once, and not
  // a hundred in the middle of a swipe.
  var sheets = { keys: null, apps: null };
  function sheet(kind, stamp) {
    return fetch('/icon/sheet/' + kind + '/' + stamp + '.json').then(function (r) { return r.json(); }).then(function (j) {
      var img = new Image();
      img.src = '/icon/sheet/' + kind + '/' + j.name + '.png';
      return (img.decode ? img.decode() : new Promise(function (y, n) { img.onload = y; img.onerror = n; })).then(function () {
        j.img = img; sheets[kind] = j;
        document.documentElement.style.setProperty('--sheet-' + kind, 'url(' + img.src + ')');
      });
    });
  }
  function icon(kind, i, label, what) {
    var s = sheets[kind], el;
    if (s && !s.have[i]) return tile(label, what);
    el = make('i', 'ic ' + kind);
    if (s) { el.style.backgroundPosition = -(i % s.cols) * 3.5 + 'rem ' + -Math.floor(i / s.cols) * 3.5 + 'rem'; el.style.backgroundSize = s.cols * 3.5 + 'rem ' + s.rows * 3.5 + 'rem'; }
    return el;
  }
  function art(t) {
    var a = make('span', 'art'), k = t.k;
    if (t.app) a.appendChild(icon('apps', t.app.i, t.app.label, 'app'));
    else if (k.kind === 'app' || k.kind === 'open') a.appendChild(icon('keys', t.from, k.label, k.web ? '' : 'app'));
    else if (k.kind === 'steps' && sheets.keys && sheets.keys.have[t.from]) a.appendChild(icon('keys', t.from));
    else a.innerHTML = glyph(k.action || { text: 'text', steps: 'steps', sound: 'speaker' }[k.kind] || 'hotkey');
    return a;
  }
  function paintMic() {
    micKeys.forEach(function (k) {
      var off = mic === true;
      if (k.off !== off) { k.off = off; k.art.innerHTML = glyph(off ? 'micoff' : 'micmute'); }
      toggle(k.el, 'lit', off);
      text(k.label, off ? 'Mic off' : mic === false ? 'Mic on' : 'No mic');
    });
  }
  function keyEl(t, hold, look) {
    var el = make('button', 'key'), label = make('b'), a = art(t), k = t.k || {};
    el.type = 'button'; label.textContent = t.app ? t.app.label : k.label;
    el.appendChild(a); el.appendChild(label);
    if (t.from !== undefined) { els[t.from] = el; if (open[t.from]) el.classList.add('open'); }
    if (editing && hold) return el;
    if (k.action === 'micmute') micKeys.push({ el: el, art: a, label: label });
    var asked = false, timer;
    function calm() { asked = false; el.classList.remove('lit'); label.textContent = k.label; }
    pressable(el, function () {
      if (k.confirm && !asked) {
        asked = true; el.classList.add('lit'); label.textContent = 'Tap again';
        timer = setTimeout(calm, 3000);
        return;
      }
      clearTimeout(timer);
      if (k.confirm) calm();
      if (k.kind === 'steps') { // this can take a while, and another tap stops it
        clearTimeout(el.wait); el.wait = setTimeout(function () { el.classList.add('runs'); label.textContent = 'Tap to stop'; }, 900);
      }
      U.post(t.kit ? '/kit/' + t.kit + '/' + t.n : '/key/' + t.from).then(function (r) { if (r.show) go2(r.show); else if (r.say) U.toast(r.say, 1900, r.sign || 'info'); return r; }).catch(U.oops).then(function (r) {
        if (k.kind === 'steps' && !(r && r.say === 'Stopped')) { clearTimeout(el.wait); el.classList.remove('runs'); label.textContent = k.label; }
      });
    }, hold, look);
    return el;
  }
  // Some keys open something here and do nothing on the PC.
  function go2(what) {
    var f = { showpad: Mouse.open, showclips: Clips.open, showdraw: Draw.open, showscreen: Screen.open, showapps: function () { drawer(-1); } }[what];
    if (f) f();
  }
  // Keys of apps that are open on the PC carry a dot.
  var open = {}, els = {};
  function opened(list) {
    var now = {};
    list.forEach(function (n) { now[n] = true; });
    U.calm('open', function () { open = now; for (var n in els) toggle(els[n], 'open', !!open[n]); });
  }
  function slotEl(i) {
    var t = top[i], el;
    if (t) {
      el = keyEl(t, function () { edit(true); }, function (on) { press(i, on); });
      if (editing) {
        var x = make('button', 'x');
        x.type = 'button'; x.innerHTML = glyph('x'); x.setAttribute('aria-label', 'Remove ' + (t.app ? t.app.label : t.k.label));
        pressable(x, function () { top[i] = null; put(i); });
        el.appendChild(x);
        drag(el, i);
      }
    } else if (editing) {
      el = make('button', 'key gap plus');
      el.type = 'button'; el.innerHTML = glyph('plus'); el.setAttribute('aria-label', 'Add an app');
      pressable(el, function () { drawer(i); }, U.none);
    } else el = make('div', 'key gap');
    el.dataset.slot = i;
    return el;
  }
  // The pressed look is one light that is laid over the key, so the page itself is never drawn again.
  var light = $('touch');
  function press(i, on) {
    if (on) { var c = i % PER; light.style.transform = 'translate(' + (c % 6) * (width() - gap() + rem * .5) / 6 + 'px,' + Math.floor(c / 6) * 8 * rem + 'px)'; }
    light.style.transition = on ? 'none' : 'opacity .22s'; light.style.opacity = on ? 1 : 0;
  }
  function used() { for (var i = top.length - 1; i > 0 && !top[i]; i--); return Math.floor(i / PER) + 1; }
  function count() { return Math.min(MAX, used() + (editing ? 1 : 0)); } // while arranging, there is always an empty page to go on with
  function draw() {
    var n = count(), i;
    while (top.length < n * PER) top.push(null);
    micKeys = micKeys.filter(function (k) { return $('small').contains(k.el); });
    var all = document.createDocumentFragment();
    pages.innerHTML = '';
    if (!editing && !top.some(Boolean)) {
      var p = make('p', 'card');
      p.id = 'empty'; p.textContent = 'No apps here yet. Tap All apps, then hold an app to add it.';
      pages.appendChild(p);
    } else for (i = 0; i < n; i++) addPage(i);
    if (kit && !editing) addKit();
    drawDots(); paintMic(); go(page, true);
  }
  function addPage(i) {
    var s = make('section', 'page');
    s.setAttribute('aria-label', 'Page ' + (i + 1));
    for (var j = 0; j < PER; j++) s.appendChild(slotEl(i * PER + j));
    pages.appendChild(s);
  }
  function put(i) {
    var old = pages.querySelector('[data-slot="' + i + '"]');
    if (old) old.parentNode.replaceChild(slotEl(i), old);
  }
  function grow() { // a key on the last page: there has to be another empty one after it
    var n = count();
    while (top.length < n * PER) top.push(null);
    while (pages.children.length < n) addPage(pages.children.length);
    drawDots();
  }

  // ---- a ready-made page ----
  function kitPage() { return pages.querySelector('.kit'); }
  function addKit() {
    var s = make('section', 'page kit'), id = kit, old = kitPage();
    s.setAttribute('aria-label', kits[id].name);
    kits[id].keys.forEach(function (k, n) {
      s.appendChild(keyEl({ k: k, kit: id, n: n }, function () { U.toast('This page comes with Perch. You can change it on the PC, under Keys.', 4600); }, function (on) { press(n, on); }));
    });
    if (old) pages.replaceChild(s, old); else pages.appendChild(s);
  }
  function showKit(id) {
    clearTimeout(leaves);
    if (kit === id && kitPage()) return;
    kit = id; addKit(); drawDots();
    if (U.memo('kittip') !== '1') { U.memo('kittip', '1'); U.toast(kits[id].name + ' has a page of its own. Swipe for yours.', 5200, '/icon/kit/' + id); }
  }
  function dropKit() {
    var s = kitPage(); clearTimeout(leaves); kit = '';
    if (!s) return;
    var there = page === pages.children.length - 1;
    pages.removeChild(s); drawDots();
    if (there) go(home, true);
  }

  // ---- pages ----
  // Nothing here asks the page for sizes: that would make it lay everything out in the middle of a swipe.
  var rem = 16;
  function gap() { return rem * .625; }
  function width() { return rem * 58.625; }
  var slides = null;
  function shift(x, slide) {
    U.busy(slide ? 380 : 160);
    if (slides !== !!slide) { slides = !!slide; pages.style.transition = slide ? 'transform .3s cubic-bezier(.2, .85, .25, 1)' : 'none'; }
    pages.style.transform = 'translate3d(' + Math.round(x) + 'px, 0, 0)'; // whole pixels: between two of them the page would be drawn anew
  }
  function go(n, now) {
    page = Math.max(0, Math.min(pages.children.length - 1, n));
    shift(-page * width(), !now);
    showDot();
  }
  function drawDots() {
    var row = $('dotrow'), own = count(), n = own + (kit && !editing ? 1 : 0);
    row.innerHTML = '';
    for (var i = 0; i < n; i++) (function (i) {
      var d = make('button');
      d.type = 'button'; d.setAttribute('aria-label', i < own ? 'Page ' + (i + 1) : kits[kit].name);
      if (editing && i === n - 1 && !filled(i)) d.className = 'new';
      if (i === own) {
        var im = make('img');
        d.className = 'kitdot'; im.alt = ''; im.onerror = function () { d.innerHTML = glyph('app'); }; im.src = '/icon/kit/' + kit;
        d.appendChild(im);
      }
      pressable(d, function () { go(i); });
      row.appendChild(d);
    })(i);
    dots.hidden = n < 2; dots.count = n;
    showDot();
  }
  function filled(p) { return top.slice(p * PER, p * PER + PER).some(Boolean); }
  function showDot() { $('dotnow').style.transform = 'translate(' + (page - (dots.count - 1) / 2) * 1.6 * rem + 'px, 0)'; dots.dataset.page = page; toggle(dots, 'onkit', !!kit && page === dots.count - 1); }
  // An app on the PC can have a page of its own. It comes with the app, and the page from before comes back
  // afterwards, unless somebody has turned the page in the meantime.
  var leadTo = -1, leadKit = '', led = -1, home = 0, late = false;
  function lead(p, id) {
    leadTo = p; leadKit = id || ''; late = editing || !!pull || isUp || !last;
    if (late) return;
    if (kits[leadKit]) { showKit(leadKit); p = pages.children.length - 1; }
    else { if (!(p >= 0 && p < count() && filled(p))) p = -1; if (kit) { clearTimeout(leaves); leaves = setTimeout(dropKit, 340); } } // once it has slid away
    if (p >= 0) {
      if (led < 0) home = page;
      led = p;
      if (page !== p) go(p);
    } else if (led >= 0) {
      var stayed = page === led; led = -1;
      if (stayed && home !== page) go(home);
    }
  }
  function catchUp() { if (late) setTimeout(function () { if (late) lead(leadTo, leadKit); }, 350); }

  // A flick turns the page, and so does a slow pull past a fifth of it. Swiping up opens the drawer, as on a
  // phone. While arranging, a finger on a key moves that key instead.
  var pull = null;
  frame.addEventListener('pointerdown', function (e) {
    if (pull || e.button > 0 || (editing && e.target.closest('.key:not(.plus)'))) return;
    pull = { id: e.pointerId, x: e.clientX, y: e.clientY, way: '', trail: [] };
  });
  frame.addEventListener('pointermove', function (e) {
    if (!pull || pull.id !== e.pointerId) return;
    var dx = e.clientX - pull.x, dy = e.clientY - pull.y;
    if (!pull.way) {
      if (Math.abs(dx) > 20 && Math.abs(dx) > Math.abs(dy)) {
        pull.way = 'side'; pull.x += dx; dx = 0;
        try { frame.setPointerCapture(e.pointerId); } catch (x) { }
      } else if (dy < -20 && !editing) {
        pull.way = 'up'; pull.y += dy; dy = 0; ready(-1);
        try { frame.setPointerCapture(e.pointerId); } catch (x) { }
      } else return;
    }
    if (pull.way === 'up') { pull.trail.push([e.timeStamp, e.clientY]); if (pull.trail.length > 6) pull.trail.shift(); lift(Math.min(0, dy * 1.7)); return; }
    pull.trail.push([e.timeStamp, e.clientX]);
    if (pull.trail.length > 6) pull.trail.shift();
    var end = page === 0 && dx > 0 || page === pages.children.length - 1 && dx < 0;
    shift(-page * width() + (end ? dx * .25 : dx));
  });
  ['pointerup', 'pointercancel'].forEach(function (t) {
    frame.addEventListener(t, function (e) {
      if (!pull || pull.id !== e.pointerId) return;
      var p = pull; pull = null; catchUp();
      if (p.way === 'up') {
        var q = p.trail[0], u = q && e.timeStamp > q[0] ? (e.clientY - q[1]) / (e.timeStamp - q[0]) : 0;
        if (t === 'pointerup' && (e.clientY - p.y < -90 || u < -.35)) raise(); else close();
        return;
      }
      if (p.way !== 'side') return;
      var dx = e.clientX - p.x, a = p.trail[0], ms = a ? e.timeStamp - a[0] : 0, v = ms > 0 && t === 'pointerup' ? (e.clientX - a[1]) / ms : 0; // pixels in a millisecond
      var w = width(), by = t === 'pointercancel' ? 0 : dx < -w * .2 || (v < -.3 && dx < 0) ? 1 : dx > w * .2 || (v > .3 && dx > 0) ? -1 : 0;
      go(page + by);
    });
  });
  frame.addEventListener('focusin', function (e) { // with a keyboard, the page follows
    frame.scrollLeft = 0;
    var i = Array.prototype.indexOf.call(pages.children, e.target.closest('.page'));
    if (i >= 0 && i !== page && !pull && !held) go(i);
  });

  // ---- arranging ----
  function refs() { return JSON.stringify(top.slice(0, used() * PER).map(function (t) { return !t ? null : t.app ? { app: t.app.code } : { key: t.from }; })); }
  var idle;
  function awake() { clearTimeout(idle); if (editing) idle = setTimeout(done, 120000); }
  document.addEventListener('pointerdown', awake);
  function edit(redraw) {
    if (editing) return;
    if (kit) { dropKit(); led = -1; late = true; }
    before = refs(); editing = true;
    toggle($('deck'), 'editing', true);
    if (redraw) draw();
    awake();
  }
  function done() {
    if (!editing) return;
    var now = refs(), next = waiting;
    drop(false); editing = false; waiting = null; clearTimeout(idle);
    toggle($('deck'), 'editing', false); catchUp();
    if (now === before) { if (next) set(next); else draw(); return; }
    draw();
    U.post('/arrange', { rev: rev, top: JSON.parse(now) }).catch(function (e) { // the PC answers with the new keys
      U.oops(e);
      if (next) set(next); else location.reload();
    });
  }
  pressable($('done'), done);

  // One key moves at a time. It trades places with the key it is dropped on.
  var held = null;
  function drag(el, i) {
    el.addEventListener('pointerdown', function (e) {
      if (held || e.button > 0 || e.target.closest('.x')) return;
      held = { id: e.pointerId, el: el, from: i, x: e.clientX, y: e.clientY, over: null };
      try { el.setPointerCapture(e.pointerId); } catch (x) { }
    });
    el.addEventListener('pointermove', function (e) {
      if (!held || held.id !== e.pointerId) return;
      if (!held.fly) {
        if (Math.abs(e.clientX - held.x) + Math.abs(e.clientY - held.y) < 10) return;
        var r = el.getBoundingClientRect(), c = held.fly = el.cloneNode(true);
        c.className = 'key flying'; c.style.width = r.width + 'px'; c.style.height = r.height + 'px';
        held.dx = r.left - held.x; held.dy = r.top - held.y;
        $('deck').appendChild(c); el.classList.add('hole'); U.buzz('firm');
      }
      held.fly.style.transform = 'translate(' + (e.clientX + held.dx) + 'px,' + (e.clientY + held.dy) + 'px)';
      var at = document.elementFromPoint(e.clientX, e.clientY), to = at && at.closest('#pages [data-slot]');
      if (to !== held.over) { if (held.over) held.over.classList.remove('over'); held.over = to; if (to) { to.classList.add('over'); if (to !== el) U.buzz('notch'); } }
      // At the side, the next page comes.
      var b = frame.getBoundingClientRect(), side = e.clientX > b.right - b.width * .045 ? 1 : e.clientX < b.left + b.width * .045 ? -1 : 0;
      if (side !== held.side) { held.side = side; clearTimeout(held.turn); if (side) held.turn = setTimeout(turn, 450); }
    });
    ['pointerup', 'pointercancel'].forEach(function (t) { el.addEventListener(t, function (e) { if (held && held.id === e.pointerId) drop(t === 'pointerup'); }); });
  }
  function turn() {
    if (!held || !held.side) return;
    var n = page + held.side;
    if (n >= 0 && n < pages.children.length) { U.buzz('notch'); go(n); }
    held.turn = setTimeout(turn, 900);
  }
  function drop(put2) {
    var h = held; held = null;
    if (!h) return;
    clearTimeout(h.turn);
    if (h.fly) h.fly.parentNode.removeChild(h.fly);
    h.el.classList.remove('hole');
    if (h.over) h.over.classList.remove('over');
    if (!put2 || !h.fly || !h.over) return;
    var to = +h.over.dataset.slot, t = top[to];
    if (to === h.from) return;
    top[to] = top[h.from]; top[h.from] = t;
    put(h.from); put(to); grow();
  }

  // ---- every app ----
  // The list is made once, ahead of time, and waits below the screen. Opening it only moves it up.
  var apps = null, built = null, typed = '', place = -1, fresh = 0, isUp = false;
  function plain(s) { return (s.normalize ? s.normalize('NFD').replace(/[\u0300-\u036f]/g, '') : s).toLowerCase(); }
  function load() {
    return fetch('/apps').then(function (r) { if (!r.ok) throw new Error('The PC didn’t answer.'); return r.json(); }).then(function (l) {
      fresh = Date.now();
      if (apps && built && JSON.stringify(apps) === JSON.stringify(l)) return;
      l.forEach(function (a, i) { a.i = i; });
      return sheet('apps', l.length + '-' + (l.length ? l[0].code : '')).then(function () { apps = l; U.calm('build', build); });
    });
  }
  function build() {
    if (!apps) return;
    var box = $('applist'), all = document.createDocumentFragment();
    built = apps.map(function (a) {
      var el = make('button', 'app'), pic = icon('apps', a.i, a.label, 'app'), name = make('b'), words = plain(a.name).split(/[^a-z0-9]+/).filter(Boolean);
      el.type = 'button'; name.textContent = a.name;
      el.appendChild(pic); el.appendChild(name);
      pressable(el, function () { choose(a); }, function () { if (place < 0) add(a); else choose(a); });
      all.appendChild(el);
      return { el: el, starts: words.map(function (w, i) { return words.slice(i).join(''); }) };
    });
    if (!apps.length) { var p = make('p', 'note'); p.textContent = 'The PC didn’t list any apps. Close this and try again in a moment.'; all.appendChild(p); }
    box.innerHTML = ''; box.appendChild(all);
    filter(); rehearse();
  }
  // The browser only draws what is on the screen. So once nobody touches the tablet, the list stands there for a
  // moment, invisible, and is ready when it is needed for the first time.
  var touched = 0, soon;
  document.addEventListener('pointerdown', function () { touched = Date.now(); }, true);
  function rehearse() {
    clearTimeout(soon);
    soon = setTimeout(function () {
      if (isUp || pull || Date.now() - touched < 3000) { if (!isUp) rehearse(); return; }
      var d = $('drawer').style;
      d.transition = 'none'; d.opacity = '.002'; d.transform = 'translate3d(0, 0, 0)';
      setTimeout(function () { if (isUp || pull) { d.opacity = ''; return; } d.transform = 'translate3d(0, 100%, 0)'; d.opacity = ''; }, 260);
    }, 1500);
  }
  function hit(s) { return typed === '#' ? /^[0-9]/.test(s) : s.indexOf(typed) === 0; }
  function filter() {
    var next = {}, n = 0;
    (built || []).forEach(function (b) {
      var on = false;
      b.starts.forEach(function (s) {
        if (typed === '' && /^[0-9]/.test(s)) next['#'] = true;
        if (hit(s)) { on = true; if (typed !== '#') next[s.charAt(typed.length)] = true; }
      });
      if (b.el.hidden === on) b.el.hidden = !on;
      if (on) n++;
    });
    if (!typed) n = (built || []).length;
    text($('typed'), typed ? typed.toUpperCase() : 'Search');
    toggle($('typed'), 'none', !typed);
    text($('found'), built ? n + (n === 1 ? ' app' : ' apps') : '');
    Array.prototype.forEach.call($('letters').children, function (b) {
      var k = b.dataset.k;
      b.disabled = k === 'back' ? !typed : !next[k];
    });
  }
  'abcdefghijklmnopqrstuvwxyz#'.split('').concat('back').forEach(function (k) {
    var b = make('button');
    b.type = 'button'; b.dataset.k = k;
    if (k === 'back') { b.innerHTML = glyph('erase'); b.setAttribute('aria-label', 'Delete a letter'); }
    else if (k === '#') { b.textContent = '0–9'; b.className = 'word'; }
    else b.textContent = k.toUpperCase();
    pressable(b, function () {
      if (b.disabled || !isUp) return;
      typed = k === 'back' ? typed.slice(0, -1) : typed + k;
      $('applist').scrollTop = 0;
      filter();
    });
    $('letters').appendChild(b);
  });
  // slot is the place an app is wanted for, or -1 to open one.
  function ready(slot) {
    place = slot;
    if (typed) { typed = ''; filter(); }
    text($('drawertitle'), slot < 0 ? 'All apps' : 'Choose an app');
    text($('drawerhint'), slot < 0 ? 'Tap to open. Hold to add to a page.' : 'It goes in the place you tapped.');
    text($('drawerback').querySelector('b'), slot < 0 ? 'Deck' : 'Back');
    if ($('applist').scrollTop) $('applist').scrollTop = 0;
    if (Date.now() - fresh > 60000) U.calm('load', function () { load().catch(function () { }); });
  }
  function lift(y) { U.busy(200); $('drawer').style.opacity = ''; $('drawer').style.transition = 'none'; $('drawer').style.transform = 'translate3d(0, calc(100% + ' + Math.round(y) + 'px), 0)'; } // between two pixels it would be drawn anew at every step
  function raise() { move(true); }
  function move(up) {
    var d = $('drawer');
    U.busy(460); isUp = up;
    d.style.opacity = '';
    d.style.transition = 'transform ' + (up ? '.38s cubic-bezier(.16, 1, .3, 1)' : '.26s cubic-bezier(.4, 0, .7, .3)');
    d.style.transform = up ? 'translate3d(0, 0, 0)' : 'translate3d(0, 100%, 0)';
    d.setAttribute('aria-hidden', !up); toggle(d, 'up', up);
    if (!up) catchUp();
  }
  function drawer(slot) { ready(slot); raise(); if (!built) load().catch(U.oops); }
  function close() { move(false); }
  function choose(a) {
    if (!isUp) return; // a tap while it slides away
    if (place >= 0) { top[place] = { app: a }; put(place); grow(); close(); return; }
    U.post('/apps/' + a.code).catch(U.oops);
    U.toast('Opening ' + a.label, 1900, '/icon/app/' + a.code);
    close();
  }
  // The first empty place from the page in front onwards, or a new page.
  function add(a) {
    edit(false); draw(); close();
    var i = page * PER, n = top.length;
    while (i < n && top[i]) i++;
    if (i === n) for (i = 0; i < n && top[i]; i++);
    if (i === n) { U.toast('All ' + MAX + ' pages are full. Remove a key first.', 4500, 'warn'); return; }
    top[i] = { app: a }; put(i); grow();
    go(Math.floor(i / PER));
    var el = pages.querySelector('[data-slot="' + i + '"]');
    el.classList.add('fresh'); setTimeout(function () { el.classList.remove('fresh'); }, 1600);
  }
  // Pulling it down puts it away again. In the list that works from the top of it. Further down a finger scrolls.
  var down = null;
  $('applist').addEventListener('scroll', function () { toggle($('applist'), 'below', $('applist').scrollTop > 0); }, { passive: true });
  $('drawer').addEventListener('pointerdown', function (e) {
    if (!isUp && e.isTrusted) { // it rehearses, and the finger means what can be seen
      var d = $('drawer'); d.style.transition = 'none'; d.style.transform = 'translate3d(0, 100%, 0)'; d.style.opacity = '';
      if (d.hasPointerCapture(e.pointerId)) d.releasePointerCapture(e.pointerId);
      if (e.target.hasPointerCapture(e.pointerId)) e.target.releasePointerCapture(e.pointerId);
      e.stopPropagation();
      var below = document.elementFromPoint(e.clientX, e.clientY);
      if (below) below.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, pointerId: e.pointerId, pointerType: e.pointerType, isPrimary: e.isPrimary, clientX: e.clientX, clientY: e.clientY }));
    }
  }, true);
  $('drawer').addEventListener('pointerdown', function (e) {
    if (down || e.button > 0 || !isUp || $('applist').contains(e.target) && $('applist').scrollTop > 0) return;
    down = { id: e.pointerId, x: e.clientX, y: e.clientY, on: false, trail: [] };
  });
  $('drawer').addEventListener('pointermove', function (e) {
    if (!down || down.id !== e.pointerId) return;
    var dy = e.clientY - down.y;
    if (!down.on) {
      if (Math.abs(e.clientX - down.x) > 24 || dy < -20) { down = null; return; }
      if (dy < 16) return;
      down.on = true; down.y += dy; dy = 0;
      try { $('drawer').setPointerCapture(e.pointerId); } catch (x) { } // so that no app opens
    }
    down.trail.push([e.timeStamp, e.clientY]); if (down.trail.length > 6) down.trail.shift();
    U.busy(200); $('drawer').style.transition = 'none'; $('drawer').style.transform = 'translate3d(0, ' + Math.max(0, Math.round(dy * 1.4)) + 'px, 0)';
  });
  ['pointerup', 'pointercancel'].forEach(function (t) {
    $('drawer').addEventListener(t, function (e) {
      if (!down || down.id !== e.pointerId) return;
      var p = down, q = p.trail[0], v = q && e.timeStamp > q[0] ? (e.clientY - q[1]) / (e.timeStamp - q[0]) : 0; down = null;
      if (p.on && isUp) move(!(t === 'pointerup' && (e.clientY - p.y > 110 && v > -.2 || v > .35)));
    });
  });
  $('drawerback').innerHTML = glyph('back') + '<b>Deck</b>';
  pressable($('drawerback'), close);
  $('appsopen').innerHTML = glyph('grid') + '<b>All apps</b>';
  pressable($('appsopen'), function () { drawer(-1); });
  setTimeout(function () { load().catch(function () { }); }, 1200);

  var last = null;
  function set(m) {
    if (editing) { waiting = m; return; }
    if (!last) apply(m); // at the start the names come at once, and the icons a moment later
    last = m;
    sheet('keys', m.rev).catch(function () { }).then(function () {
      if (last !== m) return;
      if (editing) { waiting = m; return; }
      U.calm('keys', function () { if (last === m && !editing) apply(m); });
    });
  }
  function apply(m) {
    rev = m.rev; kits = m.kits || {}; els = {};
    var all = m.keys.map(function (k, i) { return k.kind ? { from: i, k: k } : null; });
    top = all.slice(0, PER).concat(all.slice(PER + SMALL));
    $('small').innerHTML = ''; micKeys = [];
    all.slice(PER, PER + SMALL).forEach(function (t) { $('small').appendChild(t ? keyEl(t) : make('div', 'key gap')); });
    draw();
    if (led < 0) lead(leadTo, leadKit);
  }
  return {
    set: set, lead: lead, opened: opened, mic: function (v) { mic = v; paintMic(); }, fit: function (r) { rem = r; go(page, true); },
    appsChanged: function () { load().catch(function () { }); }
  };
})();
