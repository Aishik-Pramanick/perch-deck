/* Kept plain on purpose: it has to run well on a slow tablet with an old browser engine. */
(function () {
  'use strict';
  if (!window.Island) { var nothing = function () { }; window.Island = { set: nothing, say: nothing, stats: nothing, fit: nothing, close: nothing }; }
  var $ = U.$, text = U.text, toggle = U.toggle, make = U.make, post = U.post, oops = U.oops, pressable = U.pressable, slider = U.slider, limit = U.limit, sender = U.sender;

  // ---- numbers, each with its own picture ----
  var POINTS = 31; // two seconds each
  var stats = ['CPU', 'GPU', 'RAM'].map(function (name) {
    var el = make('section', 'stat card');
    el.dataset.n = name;
    el.innerHTML = '<canvas aria-hidden="true"></canvas><b></b><p class="num"><i style="font-style:normal"></i><small>%</small></p><p class="side"></p>';
    el.querySelector('b').textContent = name;
    $('stats').appendChild(el);
    return { name: name, el: el, side: el.querySelector('.side'), num: el.querySelector('i'), unit: el.querySelector('small'), cv: el.querySelector('canvas'), v: null, bars: [], half: false, high: 0 };
  });

  // Red means "look at this", so a short spike doesn't count: it takes five high seconds in a row.
  function setStat(s, v, limit, side, sideHot) {
    text(s.side, v === null ? side || 'No reading' : side);
    toggle(s.side, 'hot', sideHot);
    s.unit.hidden = v === null;
    s.v = v;
    if (v === null) { text(s.num, '–'); s.high = 0; s.hot = false; toggle(s.el, 'hot', false); draw(s); return; }
    text(s.num, String(Math.round(v)));
    s.high = v >= limit ? s.high + 1 : 0;
    s.hot = s.high >= 5;
    toggle(s.el, 'hot', s.hot);
    if (s.half) s.bars[s.bars.length - 1] = Math.max(s.bars[s.bars.length - 1], v);
    else { s.bars.push(v); if (s.bars.length > POINTS) s.bars.shift(); }
    s.half = !s.half;
    draw(s);
  }
  function draw(s) {
    var c = s.cv, dpr = window.devicePixelRatio || 1, w = Math.round(c.clientWidth * dpr), h = Math.round(c.clientHeight * dpr), T = Theme.is;
    if (!w) return;
    var sig = s.name === 'CPU' ? '' : [Math.round(s.v), s.hot, w, T.accent, T.bg].join(); // the other two only change with the number
    if (sig && sig === s.sig) return;
    s.sig = sig;
    if (c.width !== w || c.height !== h) { c.width = w; c.height = h; }
    var g = c.getContext('2d');
    g.setTransform(1, 0, 0, 1, 0, 0);
    g.clearRect(0, 0, w, h);
    g.lineCap = g.lineJoin = 'round';
    PICTURE[s.name](g, s, T, w, h);
  }
  var PICTURE = {
    // The last minute as a stream: the busier the processor was, the wider it runs.
    CPU: function (g, s, T, w, h) {
      var n = s.bars.length, step = w / (POINTS - 1), y = h * .55, i;
      if (!n) return;
      var flow = s.hot ? [T.flow[0], T.hotfill, T.hotfill, T.hot] : T.flow;
      var fill = g.createLinearGradient(0, 0, w, 0);
      fill.addColorStop(0, flow[0]); fill.addColorStop(.24, flow[1]); fill.addColorStop(.58, flow[2]); fill.addColorStop(1, flow[3]);
      g.fillStyle = fill;
      function band(k) {
        var up = [], down = [];
        for (i = 0; i < n; i++) { var x = w - (n - 1 - i) * step, d = i || n === POINTS ? h * (.02 + s.bars[i] / 100 * .44) * k : 0; up.push([x, y - d]); down.push([x, y + d * .92]); }
        g.beginPath(); g.moveTo(up[0][0], up[0][1]); curve(up); down.reverse(); g.lineTo(down[0][0], down[0][1]); curve(down); g.closePath(); g.fill();
      }
      function curve(p) { for (var q = 1; q < p.length; q++) { var m = (p[q - 1][0] + p[q][0]) / 2; g.bezierCurveTo(m, p[q - 1][1], m, p[q][1], p[q][0], p[q][1]); } }
      g.globalAlpha = .20; band(1.45); g.globalAlpha = .38; band(1.12); g.globalAlpha = 1; band(.72);
    },
    GPU: function (g, s, T, w) {
      var u = w / 116, N = 15, on = s.v === null ? 0 : Math.round(N * s.v / 100);
      if (s.v > 0 && !on) on = 1;
      g.setTransform(u, 0, 0, u, 0, 0);
      g.lineWidth = 2;
      for (var i = 0; i < N; i++) {
        var a = Math.PI * (1 + i / N) + .03, b = Math.PI * (1 + (i + 1) / N) - .03;
        g.beginPath();
        [[a, 37], [a, 55], [b, 55], [b, 37]].forEach(function (p, k) { g[k ? 'lineTo' : 'moveTo'](58 + p[1] * Math.cos(p[0]), 58 + p[1] * Math.sin(p[0])); });
        g.closePath();
        g.fillStyle = g.strokeStyle = i >= on ? T.off : s.hot ? T.hotfill : mix(T.accent, T.high, on > 1 ? i / (on - 1) : 1);
        g.fill(); g.stroke();
      }
    },
    RAM: function (g, s, T, w) {
      var u = w / 84, on = s.v === null ? 0 : Math.round(40 * s.v / 100);
      g.setTransform(u, 0, 0, u, 0, 0);
      for (var i = 0; i < 40; i++) {
        var a = (-90 + i * 9) * Math.PI / 180, lit = i < on;
        g.beginPath(); g.moveTo(42 + 30 * Math.cos(a), 42 + 30 * Math.sin(a)); g.lineTo(42 + 40 * Math.cos(a), 42 + 40 * Math.sin(a));
        g.lineWidth = lit ? 3 : 2; g.strokeStyle = lit ? s.hot ? T.hot : T.mark : T.dim; g.stroke();
      }
    }
  };
  function mix(a, b, k) {
    return 'rgb(' + [1, 3, 5].map(function (i) { var x = parseInt(a.substr(i, 2), 16); return Math.round(x + (parseInt(b.substr(i, 2), 16) - x) * k); }).join() + ')';
  }
  Theme.change(function () { stats.forEach(draw); });
  function fit() {
    document.documentElement.style.fontSize = Math.min(window.innerWidth / 80, window.innerHeight / 50) + 'px';
    stats.forEach(draw);
    var r = parseFloat(document.documentElement.style.fontSize);
    Island.fit(r); Keys.fit(r);
  }

  // ---- facts ----
  function speed(b) {
    if (b >= 1e6) return (b / 1e6).toFixed(b >= 1e7 ? 0 : 1) + ' MB/s';
    return Math.round(b / 1e3) + ' kB/s';
  }
  function size(b) { return b >= 1e12 ? (b / 1e12).toFixed(1) + ' TB' : Math.round(b / 1e9) + ' GB'; }
  function gib(b) { return Math.round(b / 1073741824); }
  var factEls = {};
  ['net', 'disk', 'tablet'].forEach(function (k) {
    var e = make('div');
    e.innerHTML = '<dt></dt><dd></dd>';
    $('facts').appendChild(e);
    factEls[k] = e;
  });
  function fact(k, name, value, hot) {
    var e = factEls[k];
    e.hidden = value === null;
    if (value === null) return;
    text(e.firstChild, name); text(e.lastChild, value); toggle(e, 'hot', hot);
  }

  function degrees(v) { return v === null ? '' : Math.round(v) + '°C'; }
  var seq = -1;
  function onStats(s) { Island.stats(s); U.calm('stats', function () { paintStats(s); }); }
  function paintStats(s) {
    if (s.seq !== seq) { seq = s.seq; readings(s); } // a volume change resends the same readings
    Keys.mic(s.micMuted); Mixer.output(s.output);
    if (!volume.busy && Date.now() > holdVolume && !(s.volumeN < changes)) setVolume(s.volume, s.muted);
  }
  function readings(s) {
    text($('time'), s.time); text($('half'), s.half || '');
    text($('date'), s.date);
    setStat(stats[0], s.cpu, 90, [s.busy, degrees(s.cpuTemp)].filter(Boolean).join(', '), s.cpuTemp >= 90);
    setStat(stats[1], s.gpu, 97, degrees(s.gpuTemp), s.gpuTemp >= 85);
    setStat(stats[2], s.mem, 92, gib(s.memUsed) + ' of ' + gib(s.memTotal) + ' GB');
    fact('net', 'Download', s.down === null ? null : speed(s.down));
    var d = (s.disks || [])[0];
    fact('disk', d ? 'Free on ' + d.name.charAt(0) : '', d ? size(d.free) : null, d && d.free < d.total * .05);
    var b = s.tablet;
    fact('tablet', 'Tablet', b ? b.level + '%' + (b.state === 'draining' ? ', draining' : '') : null, b && b.state === 'draining' && b.level < 30);
  }

  // ---- sound ----
  var vol, muted = false, holdVolume = 0;
  var volume = slider($('volume'), function () { return vol; }, function (v) {
    v = limit(v);
    if (v === vol && !muted) return;
    holdVolume = Date.now() + 1500;
    setVolume(v, false);
    sendVolume(v);
  });
  var sendVolume = sender('/volume', function (v) { return { level: v, muted: false }; }, function () { holdVolume = Date.now() + 400; });
  function setVolume(v, m) {
    if (v === vol && m === muted) return;
    var off = m || v === null, was = $('sound').classList.contains('muted');
    vol = v;
    volume.show(v || 0);
    text($('vtext'), v === null ? 'No sound' : m ? 'Muted' : String(v));
    if (m === muted && off === was) return;
    muted = m;
    toggle($('vtext'), 'words', off);
    toggle($('sound'), 'muted', off);
    toggle($('mute'), 'lit', m);
    $('mute').innerHTML = glyph(m ? 'mute' : 'sound');
    $('mute').setAttribute('aria-pressed', m);
  }

  // Windows reports a change the moment it happens, for example from the keyboard. The number counts them: a
  // reading from before the last one would show the old volume again for a second.
  var changes = 0, missed, told = 3;
  function onVolume(m) {
    changes = Math.max(changes, m.n);
    clearTimeout(missed);
    if (volume.busy || Date.now() <= holdVolume) { // a finger on the tablet goes first
      missed = setTimeout(function () { onVolume(m); }, Math.max(50, holdVolume - Date.now() + 5));
      return;
    }
    setVolume(m.level, m.muted);
    if (told > 0) { told--; requestAnimationFrame(function () { post('/volume/seen', { n: m.n }).catch(U.none); }); }
  }

  // ---- brightness ----
  var lights = [], holdLights = 0, waiting = null, together = U.memo('together') === '1';
  function paintTogether() { $('together').setAttribute('aria-pressed', together); }
  pressable($('together'), function () {
    together = !together; paintTogether();
    U.memo('together', together ? '1' : '');
  });
  paintTogether();
  var sendLights = sender('/brightness', function (v) { return { levels: v }; }, function () { holdLights = Date.now() + 1200; setTimeout(function () { if (waiting) onLights(waiting); }, 1300); });
  function dragging() { return lights.some(function (l) { return l.slide.busy; }); }
  function onLights(list) {
    waiting = null;
    if (dragging() || Date.now() < holdLights) { waiting = list; return; }
    var same = list.length === lights.length && list.every(function (l, i) { return l.id === lights[i].id && l.name === lights[i].name; });
    if (!same) {
      $('rows').innerHTML = '';
      toggle($('rows'), 'many', list.length > 4);
      lights = list.map(function (l) {
        var el = make('div', 'lamp'), top = make('p'), name = make('span'), num = make('em'), bar = make('div', 'bar');
        name.textContent = l.name;
        bar.setAttribute('role', 'slider'); bar.tabIndex = 0; bar.setAttribute('aria-label', l.name + ' brightness'); bar.setAttribute('aria-valuemin', 0); bar.setAttribute('aria-valuemax', 100);
        bar.appendChild(make('i')); top.appendChild(name); top.appendChild(num); el.appendChild(top); el.appendChild(bar); $('rows').appendChild(el);
        var me = { id: l.id, name: l.name, how: l.how, level: 0, from: 0, num: num };
        me.slide = slider(bar, function () { return me.level; }, function (v) { move(me, limit(v)); });
        me.slide.begin = function () { lights.forEach(function (o) { o.from = o.level; }); };
        return me;
      });
      $('together').hidden = list.length < 2;
    }
    list.forEach(function (l, i) { lights[i].how = l.how; showLight(lights[i], l.level); });
  }
  function showLight(l, v) { l.level = v; l.slide.show(v); text(l.num, v + '%'); }
  // "Together" moves every screen by the same amount, so their balance stays as it was.
  function move(me, v) {
    var by = v - me.from, out = {};
    lights.forEach(function (o) {
      if (o !== me && !together) return;
      var n = Math.max({ dim: 10, tablet: 5 }[o.how] || 0, o === me ? v : limit(o.from + by));
      if (n !== o.level) showLight(o, n);
      out[o.id] = n;
    });
    holdLights = Date.now() + 2500;
    sendLights(out);
  }

  pressable($('mute'), function () {
    if (vol === null) return;
    var m = !muted;
    holdVolume = Date.now() + 800;
    setVolume(vol, m);
    post('/volume', { muted: m }).catch(oops);
  }, U.now);
  Array.prototype.forEach.call(document.querySelectorAll('[data-media]'), function (b) {
    b.innerHTML = glyph(b.dataset.media);
    pressable(b, function () { post('/media/' + b.dataset.media).catch(oops); }, U.now);
  });

  document.addEventListener('contextmenu', function (e) { e.preventDefault(); });
  window.addEventListener('resize', fit);
  fit();
  setVolume(null, false);

  // ---- speed ----
  // The PC can swipe on the tablet by itself and ask how quickly each picture followed the one before.
  var clock = null, gaps = [];
  function measure(m) {
    if (m.on && !clock) {
      var last = 0; gaps = [];
      clock = requestAnimationFrame(function f(t) { if (last) gaps.push(t - last); last = t; clock = requestAnimationFrame(f); });
    } else if (!m.on && clock) {
      cancelAnimationFrame(clock); clock = null;
      var g = gaps.slice().sort(function (a, b) { return a - b; }), n = g.length, sum = g.reduce(function (a, b) { return a + b; }, 0);
      post('/speed', { step: m.name, pictures: n, perSecond: Math.round(n / sum * 1000), middle: Math.round(g[n >> 1]), slow: Math.round(g[Math.floor(n * .95)]), worst: Math.round(g[n - 1]), late: g.filter(function (x) { return x > 25; }).length, browser: (/Chrome\/[\d.]+/.exec(navigator.userAgent) || [''])[0], layers: document.querySelectorAll('*').length }).catch(function () { });
    }
  }

  // ---- lock screen ----
  // It belongs to the PC's service. It is loaded once and kept ready, so it can appear and leave at once.
  var lockEv = null, lockView = null;
  function followLock() {
    if (lockEv && lockEv.readyState !== 2) return;
    lockEv = new EventSource('/lock/events'); // without the service this address doesn't exist, and nothing happens
    lockEv.onmessage = function (e) {
      if (!lockView) {
        lockView = document.createElement('iframe');
        lockView.id = 'lockview'; lockView.src = '/lock/'; lockView.title = 'Lock screen';
        document.body.appendChild(lockView);
        lockView.onload = function () { // its keypad clicks as well
          lockView.contentDocument.addEventListener('pointerdown', function (e) { if (e.target.closest('button')) U.buzz('press'); }, true);
        };
      }
      var state = JSON.parse(e.data).state, open = state === 'open';
      if (state === 'off') screenOff();
      lockView.style.visibility = open ? 'hidden' : 'visible';
      Draw.cover(!open); Screen.cover(!open); Mouse.cover(!open); if (!open) Clips.close();
    };
  }

  // The PC is turning off: the tablet app switches the screen off by itself, faster than an order over the cable.
  function screenOff() { if (window.DeckApp && window.DeckApp.off) window.DeckApp.off(); }

  var lostTimer, build = null;
  var ev = new EventSource('/events');
  // The PC names the version of these screens. When it changes, load the new ones.
  ev.addEventListener('build', function (e) {
    if (build !== null && build !== e.data) location.reload();
    build = e.data;
  });
  ev.addEventListener('look', function (e) { Theme.set(JSON.parse(e.data)); });
  ev.addEventListener('lights', function (e) { onLights(JSON.parse(e.data)); });
  ev.addEventListener('keys', function (e) { Keys.set(JSON.parse(e.data)); });
  ev.addEventListener('island', function (e) { Island.set(JSON.parse(e.data)); });
  ev.addEventListener('memo', function (e) { U.memosFrom(JSON.parse(e.data)); });
  ev.addEventListener('front', function (e) { var m = JSON.parse(e.data); Keys.lead(m.page, m.kit); });
  ev.addEventListener('running', function (e) { Keys.opened(JSON.parse(e.data).keys); });
  // The tablet's app plays the PC's sound itself, next to this page.
  ev.addEventListener('sound', function (e) { if (window.DeckApp && window.DeckApp.sound) window.DeckApp.sound(JSON.parse(e.data).on); });
  // So are the camera and the microphone that apps on the PC use.
  ev.addEventListener('eye', function (e) { var m = JSON.parse(e.data); if (window.DeckApp && window.DeckApp.eye) window.DeckApp.eye(m.cam, m.mic); Island.eye(m); });
  ev.addEventListener('off', screenOff);
  ev.addEventListener('measure', function (e) { measure(JSON.parse(e.data)); });
  ev.addEventListener('apps', function () { Keys.appsChanged(); });
  ev.addEventListener('volume', function (e) { onVolume(JSON.parse(e.data)); });
  ev.addEventListener('stats', function (e) { onStats(JSON.parse(e.data)); });
  ev.onopen = function () { changes = 0; followLock(); clearTimeout(lostTimer); lostTimer = null; $('lost').hidden = true; };
  ev.onerror = function () {
    if (!lostTimer) lostTimer = setTimeout(function () { $('lost').hidden = false; }, 3000);
    if (ev.readyState === 2) setTimeout(function () { location.reload(); }, 5000);
  };
})();
