/* The island: a black pill at the top that grows when something happens. Its shape is made of four round
   corners and two bars. The graphics chip moves those by itself along one smooth curve, the path of a spring,
   so the motion stays smooth whatever else the tablet is doing. What shows inside is built and drawn before
   it is needed, so that nothing has to wait when a finger comes. */
var Island = (function () {
  'use strict';
  var $ = U.$, make = U.make, text = U.text, toggle = U.toggle;
  var root = $('island'), hit = $('islehit'), back = $('isleback'), rem = 16;

  // ---- the shape ----
  var DOT = 40, BAR = 100; // half a corner piece, and a bar piece, before they are scaled
  var parts = [], edge = make('i', 'edge');
  $('blob').appendChild(edge); // the fine line around it, only while it stands still
  for (var i = 0; i < 6; i++) { var piece = make('i', 'body ' + (i < 4 ? 'dot' : 'bar2')); $('blob').appendChild(piece); parts.push({ el: piece, i: i, run: null }); }
  function pose(p, s) {
    var w = s.w, h = s.h, r = Math.min(s.r, w / 2, h / 2), x = s.x - w / 2, i = p.i;
    if (i < 4) return 'translate(' + (i % 2 ? x + w - r - DOT : x + r - DOT).toFixed(2) + 'px,' + (i < 2 ? r - DOT : h - r - DOT).toFixed(2) + 'px) scale(' + (r / DOT).toFixed(4) + ')';
    if (i === 4) return 'translate(' + (x + r - .5).toFixed(2) + 'px,0px) scale(' + (Math.max(.01, w - 2 * r + 1) / BAR).toFixed(4) + ',' + (h / BAR).toFixed(4) + ')';
    return 'translate(' + x.toFixed(2) + 'px,' + (r - .5).toFixed(2) + 'px) scale(' + (w / BAR).toFixed(4) + ',' + (Math.max(.01, h - 2 * r + 1) / BAR).toFixed(4) + ')';
  }
  // The path of a spring as curves that the chip follows by itself. Each row is for one speed at the start:
  // speed, seconds to the farthest point, how far that is, and the curve up to there.
  var GROW = [[-2, .466, 1.0112, .288, .012, .167, 1], [0, .454, 1.0111, .303, .219, .202, 1], [2, .439, 1.0113, .317, .43, .258, 1], [4, .417, 1.012, .328, .634, .34, 1], [7, .373, 1.0154, .316, .837, .478, 1]];
  var SHRINK = [[-2, .5, 1, .22, .006, .121, 1.05], [0, .5, 1, .226, .178, .146, 1.05], [2, .5, 1, .26, .43, .171, 1.017], [4, .5, 1, .257, .615, .236, 1.02], [7, .5, 1, .253, .915, .37, .996]];
  var BACK = [.4, 0, .5, 1], BACKFOR = .24; // from the farthest point to where it stays
  function curve(rows, v) {
    v = Math.max(-2, Math.min(7, v));
    var k = 0;
    while (k < rows.length - 2 && v > rows[k + 1][0]) k++;
    var a = rows[k], b = rows[k + 1], f = (v - a[0]) / (b[0] - a[0]);
    return a.map(function (x, n) { return x + (b[n] - x) * f; });
  }
  function bend(b, x) { // the height of such a curve at x
    var lo = 0, hi = 1, m = .5;
    for (var n = 0; n < 18; n++) { m = (lo + hi) / 2; if (3 * (1 - m) * (1 - m) * m * b[0] + 3 * (1 - m) * m * m * b[2] + m * m * m < x) lo = m; else hi = m; }
    return 3 * (1 - m) * (1 - m) * m * b[1] + 3 * (1 - m) * m * m * b[3] + m * m * m;
  }
  function way(m, t) { // how much of the way is done after t seconds
    if (t <= 0) return 0;
    if (t < m.peak) return m.over * bend(m.path, t / m.peak);
    return t < m.time ? m.over + (1 - m.over) * bend(BACK, (t - m.peak) / (m.time - m.peak)) : 1;
  }
  function mix(a, b, p) { return { w: a.w + (b.w - a.w) * p, h: a.h + (b.h - a.h) * p, r: a.r + (b.r - a.r) * p, x: a.x + (b.x - a.x) * p }; }
  function css(b) { return 'cubic-bezier(' + b.map(function (x) { return x.toFixed(3); }).join() + ')'; }

  var now = { w: 118, h: 34, r: 17, x: 0 }, motion = null;
  // run moves something along: from a at the start, over b at the farthest point, to c.
  function run3(el, m, a, b, c) {
    var frames = m.time > m.peak ? [{ transform: a, easing: css(m.path) }, { transform: b, offset: m.peak / m.time, easing: css(BACK) }, { transform: c }] : [{ transform: a, easing: css(m.path) }, { transform: c }];
    return el.animate(frames, { duration: m.time * 1000, delay: m.wait, fill: 'backwards' });
  }
  function rim() { // the line belongs to the shape that stands still
    edge.style.width = now.w + 'px'; edge.style.height = now.h + 'px'; edge.style.borderRadius = now.r + 'px'; edge.style.transform = 'translateX(' + (now.x - now.w / 2) + 'px)';
    edge.style.opacity = 1;
  }
  // wait gives the content of something new a moment to be drawn before the motion begins.
  function morph(to, still, wait) {
    var from = now, v = 0;
    if (motion) {
      var t = (performance.now() - motion.t0) / 1000, p = way(motion, t), q = way(motion, t + .008);
      from = mix(motion.from, motion.to, p);
      var dw = (motion.to.w - motion.from.w) * (q - p) / .008, dh = (motion.to.h - motion.from.h) * (q - p) / .008, ew = to.w - from.w, eh = to.h - from.h;
      v = (dw * ew + dh * eh) / Math.max(400, ew * ew + eh * eh);
      if (t > 0) wait = 0;
    }
    now = to;
    if (still || !hit.animate) { motion = null; parts.forEach(function (p) { if (p.run) p.run.cancel(); p.run = null; p.el.style.transform = pose(p, to); }); rim(); return null; }
    var grows = to.w * to.h > from.w * from.h, c = curve(grows ? GROW : SHRINK, v);
    var m = motion = { from: from, to: to, peak: c[1], over: c[2], path: c.slice(3), time: c[1] + (grows ? BACKFOR : 0), wait: wait || 0 };
    m.t0 = performance.now() + m.wait; m.far = mix(from, to, m.over);
    edge.style.opacity = 0;
    parts.forEach(function (p) {
      var old = p.run, end = pose(p, to);
      p.el.style.transform = end;
      p.run = run3(p.el, m, pose(p, from), pose(p, m.far), end);
      if (old) old.cancel();
    });
    parts[0].run.onfinish = function () { if (motion === m) { motion = null; rim(); } };
    return m;
  }

  // ---- what is in it ----
  var views = {}, shown = null;
  ['compact', 'clock', 'flash', 'banner', 'open'].forEach(function (n) { views[n] = $('isle-' + n); });
  // What is in the island grows and shrinks with the shape, so it never sticks out of it.
  function inside(el, s) {
    var k = Math.min(1.04, s.w / el.box.w, s.h / el.box.h);
    return 'translateX(' + (s.x - el.box.x).toFixed(2) + 'px) scale(' + Math.max(.05, k).toFixed(4) + ')';
  }
  function fade(el, on, m, from) {
    var was = from !== undefined ? from : el.fading && el.fading.playState === 'running' ? +getComputedStyle(el).opacity : el.classList.contains('on') ? 1 : 0;
    if (el.fading) { el.fading.cancel(); el.fading = null; }
    if (el.moving) { el.moving.cancel(); el.moving = null; }
    toggle(el, 'on', on);
    if (!el.animate || !m) return;
    was = Math.max(.002, was); // not quite nothing, or it wouldn't be drawn ahead of time
    el.moving = run3(el, m, inside(el, m.from), inside(el, m.far), inside(el, m.to));
    el.fading = on
      ? el.animate([{ opacity: was, easing: 'cubic-bezier(.3, 0, .4, 1)' }, { opacity: 1 }], { duration: 260, delay: m.wait + (was < .5 ? 50 : 0), fill: 'backwards' })
      : el.animate([{ opacity: was }, { opacity: 0 }], { duration: 130, delay: m.wait, fill: 'both' });
    if (!on) { var mine = el.moving; el.fading.onfinish = function () { if (el.moving === mine) { mine.cancel(); el.moving = null; } if (el.fading) { el.fading.cancel(); el.fading = null; } }; }
  }
  function whole(size) { return { w: size.w, h: size.h, r: Math.min(size.r, size.h / 2), x: size.x || 0 }; }
  function fitBox(el, s) { el.box = s; el.style.width = s.w + 'px'; el.style.height = s.h + 'px'; el.style.marginLeft = s.x - s.w / 2 + 'px'; }
  function show(name, size, wait) { // name is the view, or null for the empty pill
    var next = name ? views[name] : null, s = whole(size);
    var same = shown === name && s.w === now.w && s.h === now.h && s.x === now.x;
    if (!same) {
      if (next) fitBox(next, s);
      U.busy(760);
      var taller = shown === name && s.h > now.h, m = morph(s, false, wait);
      if (shown !== name) {
        if (shown) fade(views[shown], false, m);
        if (next) fade(next, true, m);
      } else if (next) {
        if (name !== 'open') fade(next, true, m, name === 'flash' || name === 'banner' ? 0 : 1);
        else if (taller && next.lastChild.animate) next.lastChild.animate([{ opacity: 0 }, { opacity: 0, offset: .45 }, { opacity: 1 }], { duration: 420 }); // the row that the shape has yet to reach
      }
    }
    if (shown !== name && wait) hush(500); // it came by itself: a finger that is on its way meant something else
    shown = name;
    var side = name === 'open' ? 0 : 5;
    hit.style.width = s.w + side * 2 + 'px'; hit.style.height = s.h + side * 2.6 + 'px'; hit.style.marginLeft = s.x - s.w / 2 - side + 'px';
    hit.hidden = name === 'open' || !!front && apart();
    if (name === 'open') { clearTimeout(back.gone); back.hidden = false; }
    else if (!back.hidden && !back.gone) back.gone = setTimeout(function () { back.gone = 0; if (!open) back.hidden = true; }, 350); // a second tap beside it is not for the keys below
  }

  // Text is measured beside the page, which is much cheaper than laying it out.
  var ruler = document.createElement('canvas').getContext('2d');
  function wide(s, size, weight) { ruler.font = weight + ' ' + size + 'px Hanken'; return ruler.measureText(s).width; }

  // ---- what is going on ----
  var state = { media: null, notes: [], timer: null, eye: null }, ahead = 0, heard = 0, started = false, open = false;
  var queue = [], front = null, frontEnd = null; // banners and short messages, one after another
  function clockOf(ms) {
    var s = Math.max(0, Math.round(ms / 1000)), h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
    return (h ? h + ':' + ('0' + m).slice(-2) : m) + ':' + ('0' + s % 60).slice(-2);
  }
  function mediaAt() { // where the piece is now
    var m = state.media;
    if (!m) return 0;
    var p = m.pos + (m.state === 'playing' ? (Date.now() + ahead - m.at) * m.rate : 0);
    return m.end ? Math.min(m.end, Math.max(0, p)) : Math.max(0, p);
  }
  function timerLeft() { var t = state.timer; return !t ? 0 : t.runs ? Math.max(0, t.left - (Date.now() - t.got)) : t.left; }

  function icon(code, side) {
    var img = new Image();
    img.alt = ''; img.className = 'isleicon'; img.style.width = img.style.height = side + 'px';
    if (!code) { var b = make('span', 'isleicon none'); b.style.width = b.style.height = side + 'px'; b.innerHTML = glyph('bell'); return b; }
    img.onerror = function () { if (img.parentNode) img.parentNode.replaceChild(icon('', side), img); };
    img.src = code.charAt(0) === '/' ? code : '/icon/of/' + code;
    return img;
  }
  function put(el, art) { // a cover, without a blink when it changes
    if (el.src2 === art) return;
    el.src2 = art;
    if (!art) { el.style.backgroundImage = ''; el.classList.add('none'); return; }
    var img = new Image();
    img.onload = function () { if (el.src2 === art) { el.style.backgroundImage = 'url(' + img.src + ')'; el.classList.remove('none'); } };
    img.src = '/icon/art/' + art;
  }

  // The small forms.
  var small = { title: '', secs: '' };
  function paintSmall() {
    var m = state.media, t = state.timer, k = rem / 16, both = !!(m && t);
    bubble(both);
    if (m) {
      text($('ctitle'), m.title); put($('cart'), m.art);
      root.style.setProperty('--tone', m.color || '#dfe4ea');
      toggle(root, 'playing', m.state === 'playing');
      var w = Math.min(both ? 92 : 126, Math.ceil(wide(m.title, 15.5, 500)) + 2);
      return ['compact', { w: (98 + w) * k, h: 40 * k, r: 20 * k, x: both ? -24 * k : 0 }];
    }
    if (!t) { // the camera or the microphone
      var y = state.eye; toggle($('isle-clock'), 'live', live());
      if (y) {
        var on = live(), word = y.cam || (!on && y.off) ? 'Camera' : 'Microphone';
        symbol(word === 'Camera' ? 'cam' : 'micmute'); if (!on) word += ' off'; text($('ctime'), word); toggle($('isle-clock'), 'off', !on);
        return ['clock', { w: (Math.ceil(wide(word, 17, 600)) + 62) * k, h: 40 * k, r: 20 * k }];
      }
    }
    if (t) {
      symbol('timer');
      text($('ctime'), t.done ? 'Time’s up' : clockOf(timerLeft()));
      toggle($('isle-clock'), 'off', !t.runs && !t.done);
      return ['clock', { w: (t.done ? 142 : timerLeft() >= 3600000 ? 142 : 118) * k, h: 40 * k, r: 20 * k }];
    }
    return [null, { w: 118 * k, h: 34 * k, r: 17 * k }];
  }
  function live() { var y = state.eye; return !!(y && (y.cam || y.mic)); }
  function symbol(n) { if ($('cicon').name !== n) { $('cicon').name = n; $('cicon').innerHTML = glyph(n); } }
  // With music and a timer together, the timer sits in a drop beside the pill.
  var bubbled = false;
  function bubble(on) {
    var b = $('bubble'), k = rem / 16, m = state.media, out = 0;
    if (on) {
      var w = Math.min(92, Math.ceil(wide(m.title, 15.5, 500)) + 2) + 98;
      out = (w / 2 - 24 + 8) * k;
      drawBubble();
    }
    if (on === bubbled && (!on || b.out === out)) return;
    var was = bubbled ? b.out : 0; bubbled = on;
    var a = 'translateX(' + (was || 0) + 'px) scale(' + (b.out ? 1 : .4) + ')', z = on ? 'translateX(' + out + 'px) scale(1)' : 'translateX(0) scale(.4)';
    b.out = on ? out : 0;
    b.style.transform = z; toggle(b, 'on', on && !open);
    if (b.animate) b.animate([{ transform: a, opacity: on ? 0 : 1 }, { opacity: 1, offset: .25 }, { transform: z, opacity: on ? 1 : 0 }], { duration: 420, easing: 'cubic-bezier(.3, 1.35, .45, 1)' });
  }
  function drawBubble() {
    var t = state.timer; if (!t) return;
    $('bubblering').style.strokeDashoffset = 100 - 100 * (t.total ? timerLeft() / t.total : 0);
    toggle($('bubble'), 'done', t.done);
  }

  // ---- short messages and notifications ----
  function say(s, ms, what) { // what: a glyph's name, or an address of a picture
    s = String(s);
    for (var i = queue.length - 1; i >= 0; i--) if (queue[i].say) queue.splice(i, 1); // the newest is enough
    if (front && front.say) { front = null; clearTimeout(frontEnd); }
    queue.unshift({ say: s, ms: ms || 4200, what: what || 'info' });
    step();
  }
  function step() {
    if (open || front || !queue.length) { render(); return; }
    front = queue.shift();
    var mine = front;
    mine.since = Date.now();
    clearTimeout(frontEnd);
    frontEnd = setTimeout(function () { if (front === mine) next(); }, front.ms);
    render();
  }
  function next() { front = null; clearTimeout(frontEnd); step(); }
  function paintFlash(f) {
    var k = rem / 16, w = wide(f.say, 16.5, 500), lines = w > 400 ? 2 : 1, v = $('fwhat');
    v.innerHTML = '';
    v.className = f.what === 'warn' || f.what === 'micoff' ? 'hot' : '';
    if (f.what.charAt(0) === '/') v.appendChild(icon(f.what, 26 * k)); else v.innerHTML = glyph(f.what);
    text($('ftext'), f.say);
    return ['flash', { w: (lines > 1 ? 430 : Math.ceil(w) + 84) * k, h: (lines > 1 ? 66 : 46) * k, r: (lines > 1 ? 28 : 23) * k }];
  }
  function paintBanner(n) {
    var k = rem / 16, lines = !n.text ? 0 : wide(n.text, 16, 400) > 356 ? 2 : 1, v = $('bicon');
    v.innerHTML = ''; v.appendChild(icon(n.icon, 50 * k));
    text($('bapp'), n.app); text($('btitle'), n.title); text($('btext'), n.text);
    return ['banner', { w: 468 * k, h: [76, 96, 117][lines] * k, r: [30, 34, 36][lines] * k }];
  }

  // ---- the large form ----
  function button(cls, what, label, run) {
    var b = make('button', cls);
    b.type = 'button'; b.innerHTML = what; if (label) b.setAttribute('aria-label', label);
    U.pressable(b, function () { if (!hushed()) run(); });
    return b;
  }
  function media(what, ms) { U.post('/island/media', { do: what, ms: ms }).catch(U.oops); }
  var progress = null;
  function paintOpen() {
    var size = buildOpen();
    tick();
    if (state.media && state.media.end > 0) run();
    return ['open', size];
  }
  // Builds the large form whenever something in it changes, also while it is closed, and has it drawn unseen.
  function ahead_() {
    if (open) return;
    var was = views.open.sig, size = buildOpen();
    if (views.open.sig === was) return;
    fitBox(views.open, whole(size));
    if (views.open.animate) views.open.animate([{ opacity: .002 }, { opacity: .002 }], { duration: 220 });
  }
  function buildOpen() {
    var k = rem / 16, m = state.media, y = state.eye, box = views.open, h = 14, room = (m ? 2 : 3) - (y ? 1 : 0);
    var sig = JSON.stringify([m && [m.title, m.artist, m.art, m.state, m.next, m.prev, m.seek, m.end > 0, m.color, m.icon], state.timer && [state.timer.runs, state.timer.done], state.eye, state.notes.slice(0, room).map(function (n) { return n.id; })]);
    if (box.sig !== sig) {
      box.sig = sig; box.innerHTML = '';
      if (y) {
        var eye = make('section', 'otimer oeye'), says = make('b');
        eye.innerHTML = '<span>' + glyph(y.cam || !y.mic ? 'cam' : 'micmute') + '</span>'; toggle(eye, 'live', live());
        says.textContent = (y.who || 'An app') + (live() ? y.cam && y.mic ? ' sees and hears you' : y.cam ? ' uses the camera' : ' uses the microphone' : ' sees and hears nothing');
        eye.appendChild(says);
        if (y.cam) eye.appendChild(button('', glyph('flip'), 'The other camera', function () { U.post('/camera/flip').catch(U.oops); }));
        eye.appendChild(button(live() ? 'main' : '', live() ? 'Stop' : 'Go on', '', function () { U.post('/camera/' + (live() ? 'stop' : 'go')).catch(U.oops); }));
        box.appendChild(eye);
      }
      if (m) {
        var s = make('section', 'omedia'), art = make('span', 'oart'), t = make('div', 'otext'), a = make('b'), b = make('span');
        put(art, m.art); a.textContent = m.title; b.textContent = m.artist;
        t.appendChild(a); t.appendChild(b); s.appendChild(art); s.appendChild(t);
        if (m.icon) { var from = icon(m.icon, 26 * k); from.className += ' ofrom'; s.appendChild(from); }
        if (m.end > 0) {
          var line = make('div', 'oline'), bar = make('div', 'obar'), at = make('em'), end = make('em');
          bar.innerHTML = '<i></i>'; at.id = 'oat'; end.id = 'oend';
          line.appendChild(at); line.appendChild(bar); line.appendChild(end); s.appendChild(line);
          if (m.seek) seekable(bar);
        } else s.classList.add('short');
        var keys = make('div', 'okeys');
        keys.appendChild(button('', glyph('prev'), 'Previous', function () { media('prev'); })).disabled = !m.prev;
        keys.appendChild(button('main', glyph(m.state === 'playing' ? 'pause' : 'start'), m.state === 'playing' ? 'Pause' : 'Play', function () { media('toggle'); }));
        keys.appendChild(button('', glyph('next'), 'Next', function () { media('next'); })).disabled = !m.next;
        s.appendChild(keys); box.appendChild(s);
      }
      var c = make('section', 'otimer'), T = state.timer;
      c.innerHTML = '<span>' + glyph('timer') + '</span>';
      if (T) {
        var left = make('b'); left.id = 'oleft'; c.appendChild(left);
        if (!T.done) c.appendChild(button('', T.runs ? 'Pause' : 'Go on', '', function () { U.post('/timer', { run: !T.runs }).catch(U.oops); }));
        c.appendChild(button(T.done ? 'main' : '', T.done ? 'Done' : 'Stop', '', function () { U.post('/timer', { seconds: 0 }).catch(U.oops); }));
      } else {
        var name = make('b'); name.textContent = 'Timer'; c.appendChild(name);
        [1, 5, 10, 25].forEach(function (n) { c.appendChild(button('', n + ' min', '', function () { U.post('/timer', { seconds: n * 60 }).catch(U.oops); })); });
      }
      box.appendChild(c);
      state.notes.slice(0, room).forEach(function (n) {
        var r = make('div', 'onote'), go = make('button', 'ogo'), t = make('span'), a = make('b'), b = make('em');
        go.type = 'button'; a.textContent = n.title; b.textContent = n.app + (n.text ? ': ' + n.text : '');
        t.appendChild(a); t.appendChild(b); go.appendChild(icon(n.icon, 34 * k)); go.appendChild(t);
        U.pressable(go, function () { if (hushed()) return; close(); note(n, 'open'); });
        r.appendChild(go); r.appendChild(button('ox', glyph('x'), 'Remove', function () { note(n, 'dismiss'); }));
        box.appendChild(r);
      });
      if (!m && !state.notes.length) { var p = make('p', 'onone'); p.textContent = 'Music, videos and notifications appear here.'; box.appendChild(p); }
    }
    if (m) h += m.end > 0 ? 212 : 178;
    h += (y ? 62 : 0) + 62 + Math.min(room, state.notes.length) * 60 + (!m && !state.notes.length ? 40 : 0) + 10;
    return { w: 520 * k, h: h * k, r: 38 * k };
  }
  function run() { // the bar moves by itself until the end of the piece
    var i = views.open.querySelector('.obar i'), m = state.media, at = mediaAt() / m.end;
    if (progress) progress.cancel();
    progress = null; i.style.transform = 'scaleX(' + at + ')';
    if (m.state === 'playing' && i.animate) progress = i.animate([{ transform: 'scaleX(' + at + ')' }, { transform: 'scaleX(1)' }], { duration: Math.max(1, (m.end - mediaAt()) / m.rate), fill: 'forwards' });
  }
  function seekable(bar) {
    var id = null, i = bar.firstChild, to = 0, y0 = 0;
    function at(e) { var r = bar.getBoundingClientRect(), was = to; to = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)); if (progress) { progress.cancel(); progress = null; } i.style.transform = 'scaleX(' + to + ')'; text($('oat'), clockOf(to * state.media.end)); if (Math.floor(to * 10) !== Math.floor(was * 10)) U.buzz(to === 0 || to === 1 ? 'firm' : 'notch'); }
    bar.classList.add('can');
    bar.addEventListener('pointerdown', function (e) { if (!state.media || hushed()) return; id = e.pointerId; y0 = e.clientY; try { bar.setPointerCapture(id); } catch (x) { } at(e); });
    bar.addEventListener('pointermove', function (e) { if (e.pointerId !== id || !state.media) return; if (Math.abs(e.clientY - y0) > 40) { id = null; run(); return; } at(e); });
    bar.addEventListener('pointerup', function (e) {
      if (e.pointerId !== id) return;
      id = null;
      var m = state.media; if (!m) return;
      m.pos = Math.round(to * m.end); m.at = Date.now() + ahead; run(); media('seek', m.pos);
    });
    bar.addEventListener('pointercancel', function () { id = null; run(); });
    bar.busy = function () { return id !== null; };
  }
  function note(n, what) {
    state.notes = state.notes.filter(function (x) { return x.id !== n.id; });
    render();
    U.post('/island/note/' + n.id + '/' + what).catch(what === 'open' ? U.oops : function () { });
  }

  // On the drawing screen and the PC's screen, a hand is often up there. Notifications stay small and can't be touched.
  function apart() { return !$('draw').hidden || !$('view').hidden || !$('mouse').hidden; }
  function render() {
    var v = open ? paintOpen() : front ? (front.say ? paintFlash(front) : apart() ? paintFlash({ say: front.app + ': ' + front.title, what: front.icon ? (front.icon.charAt(0) === '/' ? front.icon : '/icon/of/' + front.icon) : 'bell' }) : paintBanner(front)) : paintSmall();
    toggle($('bubble'), 'on', bubbled && !open && !front);
    show(v[0], v[1], mine() ? 0 : 60);
  }
  function tick() {
    var t = state.timer;
    if (t && shown === 'clock') text($('ctime'), t.done ? 'Time’s up' : clockOf(timerLeft()));
    if (bubbled) drawBubble();
    if (!open) return;
    if (t && $('oleft')) text($('oleft'), t.done ? 'Time’s up' : clockOf(timerLeft()));
    var m = state.media, bar = views.open.querySelector('.obar');
    if (m && bar && !(bar.busy && bar.busy())) { text($('oat'), clockOf(mediaAt())); text($('oend'), clockOf(m.end)); }
  }
  setInterval(function () { if (open || state.timer) tick(); }, 500);
  symbol('timer');

  // ---- fingers ----
  // A touch counts when it is meant: short, in one place, with one fingertip, and not while the island has just
  // changed by itself or the finger comes straight from a swipe or a key.
  var idle, quietUntil = 0, acted = 0, down = {}, lifted = 0;
  function hush(ms) { quietUntil = Math.max(quietUntil, performance.now() + ms); }
  function hushed() { return performance.now() < quietUntil; }
  function mine() { return performance.now() - acted < 120; } // the person just did it, so there is nothing to wait for
  document.addEventListener('pointerdown', function (e) { down[e.pointerId] = !root.contains(e.target); }, true);
  ['pointerup', 'pointercancel'].forEach(function (n) { document.addEventListener(n, function (e) { if (down[e.pointerId]) lifted = performance.now(); delete down[e.pointerId]; }, true); });
  // The browser moves a touch that lands near something pressable onto it. Here only the finger's own place counts.
  var finger = null;
  document.addEventListener('touchstart', function (e) { var f = e.changedTouches[0]; finger = { x: f.clientX, y: f.clientY, t: performance.now() }; }, { capture: true, passive: true });
  function onIt() {
    if (!finger || performance.now() - finger.t > 1200) return true; // a mouse
    var r = hit.getBoundingClientRect();
    return finger.x >= r.left && finger.x <= r.right && finger.y <= r.bottom;
  }
  function others(id) { return Object.keys(down).some(function (k) { return +k !== id; }); }

  function openUp() { acted = performance.now(); open = true; front = null; clearTimeout(frontEnd); render(); stay(); hush(320); }
  function close() { if (!open) return; acted = performance.now(); open = false; clearTimeout(idle); step(); hush(400); }
  function stay() { clearTimeout(idle); idle = setTimeout(close, 40000); }
  views.open.addEventListener('pointerdown', stay);
  back.addEventListener('pointerdown', function (e) { e.preventDefault(); if (!hushed()) close(); });
  var touch = null;
  function squeeze(on) { $('blob').style.transform = on ? 'scale(1.04)' : ''; }
  hit.addEventListener('pointerdown', function (e) {
    var t = performance.now();
    if (touch || hushed() || t - lifted < 220 || others(e.pointerId) || Math.max(e.width || 0, e.height || 0) > 90) { touch = null; squeeze(false); return; }
    U.buzz('press');
    touch = { id: e.pointerId, x: e.clientX, y: e.clientY, t: t, front: front, open: shown };
    try { hit.setPointerCapture(e.pointerId); } catch (x) { }
    squeeze(true);
  });
  hit.addEventListener('pointermove', function (e) { // a finger that wanders sideways or down only passes by
    if (touch && touch.id === e.pointerId && (Math.abs(e.clientX - touch.x) > 24 || e.clientY - touch.y > 24)) { touch = null; squeeze(false); }
  });
  hit.addEventListener('pointerup', function (e) {
    if (!touch || touch.id !== e.pointerId) return;
    var dy = e.clientY - touch.y, ms = performance.now() - touch.t, f = touch.front, stale = f !== front || touch.open !== shown || !onIt();
    touch = null; squeeze(false);
    if (stale) return; // something else is there by now
    acted = performance.now();
    if (dy < -18) { if (f) next(); return; } // away with it
    if (ms < 25 || ms > 900 || Math.abs(dy) > 14) return;
    if (f && f.id !== undefined) { next(); note(f, 'open'); return; }
    if (f) { next(); return; }
    if (state.timer && state.timer.done && !state.media) { U.post('/timer', { seconds: 0 }).catch(U.oops); return; }
    openUp();
  });
  hit.addEventListener('pointercancel', function () { touch = null; squeeze(false); });
  hit.addEventListener('keydown', function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openUp(); } });
  views.open.addEventListener('keydown', function (e) { if (e.key === 'Escape') close(); });
  // Swiping the large form up closes it.
  var sy = null;
  views.open.addEventListener('pointerdown', function (e) { sy = e.target.closest('.obar') ? null : e.clientY; });
  views.open.addEventListener('pointermove', function (e) { if (sy !== null && sy - e.clientY > 45) { sy = null; close(); } });
  views.open.addEventListener('pointerup', function () { sy = null; });

  // ---- news from the PC ----
  function set(m) {
    ahead = m.now - Date.now();
    var was = state.timer;
    state.media = m.media; state.notes = m.notes || []; state.timer = m.timer;
    if (state.timer) state.timer.got = Date.now();
    state.notes.slice().reverse().forEach(function (n) {
      if (n.seq <= heard) return;
      heard = n.seq;
      if (started || m.now - n.at < 6000) { if (!open) { n.ms = 6500; queue.push(n); } }
    });
    started = true;
    queue = queue.filter(function (q) { return q.say || state.notes.some(function (n) { return n.id === q.id; }); }); // read on the PC meanwhile
    if (m.shut) { // the PC is locked: nothing private stays on the tablet
      if (open) { open = false; clearTimeout(idle); }
      if (front && !front.say) { front = null; clearTimeout(frontEnd); }
      text($('btitle'), ''); text($('btext'), ''); text($('ctitle'), ''); views.open.sig = ''; views.open.innerHTML = '';
    }
    if (front && !front.say) { // the one on show may be gone by now, or say less
      var up = front, fresh = state.notes.filter(function (n) { return n.id === up.id; })[0];
      if (fresh) { fresh.ms = up.ms; fresh.since = up.since; front = fresh; clearTimeout(frontEnd); frontEnd = setTimeout(function () { if (front === fresh) next(); }, up.since + up.ms - Date.now()); }
      else { clearTimeout(frontEnd); frontEnd = setTimeout(function () { if (front === up) next(); }, up.since + 2000 - Date.now()); }
    }
    U.calm('open', ahead_);
    if (state.timer && state.timer.done && !(was && was.done) && !open) say('Time’s up', 5000, 'timer');
    else step();
  }
  function eye(m) { // what apps on the PC use of the tablet
    var was = live(), y = m.cam || m.mic || m.off ? m : null, more = y && (y.cam && !(state.eye && state.eye.cam) || y.mic && !(state.eye && state.eye.mic));
    state.eye = y; toggle(root, 'seen', live());
    U.calm('open', ahead_);
    if (live() && more && !open) say((y.cam ? 'Camera' : 'Microphone') + ' on: ' + (y.who || 'an app'), 2800, y.cam ? 'cam' : 'micmute');
    else if (was && !live() && !y && !open) say('Camera and microphone are off', 1800, 'cam');
    else step();
  }
  var mic, low = 0;
  function stats(s) { // things worth a word
    if (s.micMuted !== null && mic !== undefined && mic !== null && s.micMuted !== mic) say(s.micMuted ? 'Microphone off' : 'Microphone on', 1800, s.micMuted ? 'micoff' : 'micmute');
    mic = s.micMuted;
    var b = s.tablet;
    if (b && b.state === 'draining' && Date.now() - low > 30 * 60000) { if (low) say('The tablet is losing charge: ' + b.level + '%', 6000, 'battery'); low = low ? Date.now() : Date.now() - 29 * 60000; }
  }
  function fit(r) { if (r === rem && started) return; rem = r; now = whole(paintSmall()[1]); motion = null; morph(now, true); render(); }
  if (document.fonts && document.fonts.load) document.fonts.load('500 16px Hanken').then(function () { render(); });
  // If anything here goes wrong, the deck goes on without it.
  function safe(f) { return function () { try { return f.apply(null, arguments); } catch (e) { U.trouble(e); } }; }
  return { set: safe(set), eye: safe(eye), say: safe(say), stats: safe(stats), fit: safe(fit), close: safe(close) };
})();
