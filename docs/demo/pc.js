/* The demo has no PC behind it, so this file plays one. It answers everything the deck asks for, and tells the
   page around it what happens. The deck itself, in the folder "deck", is the same as in Perch. */
(function () {
  'use strict';
  var APPS = ['Files', 'Browser', 'Mail', 'Notes', 'Music', 'Calendar', 'Photo editor', 'Video editor', 'Spreadsheet', 'Terminal', 'Calculator', 'Camera', 'Maps', 'Chat', 'Weather', 'Clock', 'Settings', 'Store'];
  var KIT = { 'Photo editor': 'photoshop', 'Video editor': 'premiere', 'Spreadsheet': 'excel' };
  var SONGS = [['Midnight Drive', 'The Paper Lanterns', '#ff8a5c', '#5b2a86'], ['Slow Harbour', 'Ada Lune', '#7fd1ff', '#0c4a8a'], ['Paper Planes at Dawn', 'Kite Club', '#ffd27a', '#c2453c']];
  KITS.photoshop.name = 'Photo editor'; KITS.premiere.name = 'Video editor'; KITS.excel.name = 'Spreadsheet'; // invented apps
  var act = function (id, label) { return { kind: 'action', action: id, label: label }; };
  var app = function (n) { return { kind: 'app', label: n }; };
  var small = [act('lock', 'Lock'), act('desktop', 'Desktop'), act('screenshot', 'Screenshot'), act('micmute', 'Mic'), act('switchapp', 'Switch app'), act('closeapp', 'Close app'),
    act('copy', 'Copy'), act('paste', 'Paste'), act('undo', 'Undo'), act('screenoff', 'Screens off'), Object.assign(act('sleep', 'Sleep'), { confirm: true }), Object.assign(act('shutdown', 'Shut down'), { confirm: true })];
  var second = [act('playpause', 'Play or pause'), act('prevtrack', 'Previous track'), act('nexttrack', 'Next track'), act('volup', 'Volume up'), act('voldown', 'Volume down'), act('showpad', 'Touchpad'),
    act('brighter', 'Brighter'), act('dimmer', 'Dimmer'), act('darklight', 'Dark or light'), act('snapleft', 'Snap left'), act('snapright', 'Snap right'), act('ontop', 'Keep on top'),
    act('searchpc', 'Search'), act('startmenu', 'Start menu'), act('emoji', 'Emoji'), act('recordpart', 'Record screen'), act('showclips', 'Copied texts'), { kind: 'steps', label: 'Start work', opens: ['Mail', 'Calendar', 'Browser'] }];
  var pc = {
    keys: APPS.map(app).concat(small, second), rev: 1, open: ['Browser', 'Notes'], hidden: false, dark: false,
    vol: 42, muted: false, mic: false, lights: { 1: 72, tablet: 80 }, look: { accent: '#1f62ff', light: false },
    song: 0, playing: true, pos: 61000, at: Date.now(), notes: [], timer: null, out: 'spk',
    apps: { Browser: [80, false], Music: [65, false], Chat: [55, true] }, clipsOn: true, busy: 0
  };
  var clips = ['Thank you for your order. It leaves our workshop tomorrow.', 'https://github.com/Aishik-Pramanick/perch-deck', '#1F62FF', '14 Harbour Lane, second floor'].map(function (t, i) { return { id: i + 1, text: t, more: 0 }; });
  var outs = [['tablet', 'Tablet', 'Its own speakers', 'tablet'], ['both', 'Both', 'PC and tablet', 'both'], ['spk', 'Speakers', 'On the desk', 'speaker'], ['hp', 'Headphones', 'Plugged in', 'headphones']];
  var front = function () { return pc.hidden || pc.dark ? '' : pc.open[0] || ''; };

  // ---- telling the page around it ----
  function tell(what, more) {
    if (parent !== window) parent.postMessage(Object.assign({ perch: what, open: pc.open, hidden: pc.hidden, dark: pc.dark, vol: pc.vol, muted: pc.muted, lights: pc.lights, playing: pc.playing, song: SONGS[pc.song] }, more || {}), '*');
  }
  function change(what, more) { if (what !== 'dark') pc.dark = false; tell(what, more); follow(); }
  function openApp(n) {
    if (APPS.indexOf(n) < 0) return;
    pc.open = [n].concat(pc.open.filter(function (o) { return o !== n; })).slice(0, 5);
    pc.hidden = false; pc.busy = 9; change('open', { name: n });
  }

  // ---- what the deck listens to ----
  var lines = [], sent = {};
  function send(name, data) {
    var s = typeof data === 'string' ? data : JSON.stringify(data);
    lines.forEach(function (l) { if (l.on[name]) l.on[name].forEach(function (f) { f({ data: s }); }); });
  }
  function once(name, data) { var s = JSON.stringify(data); if (sent[name] !== s) { sent[name] = s; send(name, s); } }
  window.EventSource = function (url) {
    var me = this; me.on = {}; me.readyState = 0;
    me.addEventListener = function (n, f) { (me.on[n] = me.on[n] || []).push(f); };
    me.close = function () { };
    if (url !== '/events') { me.readyState = 2; return; }
    setTimeout(function () { me.readyState = 1; lines.push(me); sent = {}; if (me.onopen) me.onopen({}); send('build', 'demo'); keys(); lights(); island(); follow(); stats(); }, 30);
  };
  function keys() {
    send('keys', { rev: pc.rev, kits: window.KITS, keys: pc.keys.map(function (k) { var o = Object.assign({}, k); delete o.opens; return o; }) });
  }
  function follow() {
    var f = front();
    once('front', KIT[f] ? { page: -1, kit: KIT[f] } : { page: -1 });
    once('running', { rev: pc.rev, keys: pc.keys.map(function (k, i) { return k.kind === 'app' && pc.open.indexOf(k.label) >= 0 ? i : -1; }).filter(function (i) { return i >= 0; }) });
  }
  function lights() { send('lights', [{ id: '1', name: 'Monitor', level: pc.lights[1], how: 'cable' }, { id: 'tablet', name: 'Tablet', level: pc.lights.tablet, how: 'tablet' }]); }
  function songAt() { return pc.playing ? pc.pos + Date.now() - pc.at : pc.pos; }
  function island() {
    var s = SONGS[pc.song];
    send('island', {
      now: Date.now(), notes: pc.notes, timer: pc.timer && { total: pc.timer.total, left: Math.max(0, pc.timer.runs ? pc.timer.end - Date.now() : pc.timer.left), runs: pc.timer.runs, done: pc.timer.done },
      media: { app: 'Music', title: s[0], artist: s[1], state: pc.playing ? 'playing' : 'paused', pos: songAt(), end: 214000, at: Date.now(), rate: 1, next: true, prev: true, seek: true, art: 's' + pc.song, icon: 'Music', color: s[2] }
    });
  }
  var cpu = 18, gpu = 9, seq = 0;
  function stats() {
    var d = new Date(), h = d.getHours();
    cpu += (14 + pc.busy * 6 + Math.random() * 16 - cpu) * .35; gpu += ((KIT[front()] ? 34 : 7) + Math.random() * 9 - gpu) * .3; if (pc.busy) pc.busy--;
    send('stats', {
      seq: ++seq, time: (h % 12 || 12) + ':' + ('0' + d.getMinutes()).slice(-2), half: h < 12 ? 'AM' : 'PM', date: d.toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' }).replace(',', ''),
      cpu: Math.min(99, cpu), gpu: Math.min(99, gpu), mem: 46 + pc.open.length * 4, memUsed: (46 + pc.open.length * 4) / 100 * 17179869184, memTotal: 17179869184, cpuTemp: 41 + cpu / 5, gpuTemp: 40 + gpu / 4, busy: cpu > 40 ? front() : '',
      down: 9e5 + Math.random() * 3e6, up: 6e4, disks: [{ name: 'C:', free: 214e9, total: 512e9 }], volume: pc.vol, muted: pc.muted, micMuted: pc.mic, output: outs.filter(function (o) { return o[0] === pc.out; })[0][1], tablet: { level: 96, state: 'charging' }
    });
  }
  setInterval(function () {
    stats();
    if (pc.playing && songAt() > 214000) skip(1);
    if (pc.timer && pc.timer.runs && Date.now() > pc.timer.end) { pc.timer.runs = false; pc.timer.done = true; pc.timer.left = 0; island(); }
  }, 1000);

  // ---- what the deck asks for ----
  function skip(by) { pc.song = (pc.song + by + SONGS.length) % SONGS.length; pc.pos = 0; pc.at = Date.now(); pc.playing = true; island(); change('media'); }
  function play(on) { pc.pos = songAt(); pc.at = Date.now(); pc.playing = on; island(); change('media'); }
  function volume(v, m) { if (v !== undefined) { pc.vol = Math.max(0, Math.min(100, v)); if (m === undefined) pc.muted = false; } if (m !== undefined) pc.muted = m; stats(); change('volume'); }
  function light(o) { Object.assign(pc.lights, o); lights(); change('light', { which: o.tablet !== undefined && o[1] === undefined ? 'tablet' : 'monitor' }); }
  function press(k) {
    var a = k.action;
    if (k.kind === 'app') { openApp(k.label); return {}; }
    if (k.kind === 'steps') { k.opens.forEach(function (n, i) { setTimeout(openApp, i * 550, n); }); return {}; }
    if (/^show/.test(a)) return a === 'showdraw' || a === 'showscreen' ? { say: 'That one needs a real PC' } : { show: a };
    if (pc.dark && a !== 'screenoff') { change('wake'); }
    switch (a) {
      case 'desktop': pc.hidden = !pc.hidden; change('desktop'); break;
      case 'switchapp': if (pc.open.length > 1) { pc.open.splice(1, 0, pc.open.shift()); pc.hidden = false; } change('open', { name: pc.open[0] }); break;
      case 'closeapp': pc.open.shift(); change('close'); break;
      case 'micmute': pc.mic = !pc.mic; stats(); return { say: pc.mic ? 'Microphone off' : 'Microphone on', sign: pc.mic ? 'micoff' : 'micmute' };
      case 'playpause': play(!pc.playing); break;
      case 'nexttrack': skip(1); break;
      case 'prevtrack': skip(-1); break;
      case 'volup': volume(pc.vol + 6); break;
      case 'voldown': volume(pc.vol - 6); break;
      case 'brighter': light({ 1: Math.min(100, pc.lights[1] + 10) }); return { say: 'Brightness ' + pc.lights[1] + '%', sign: 'bright' };
      case 'dimmer': light({ 1: Math.max(10, pc.lights[1] - 10) }); return { say: 'Brightness ' + pc.lights[1] + '%', sign: 'bright' };
      case 'darklight': pc.look = { accent: pc.look.accent, light: !pc.look.light }; send('look', pc.look); change('look', { light: pc.look.light }); break;
      case 'screenoff': case 'sleep': case 'shutdown': pc.dark = true; tell('dark', { name: a }); follow(); return { say: 'Tap any key to wake the PC', sign: 'desktop' };
      default: change('key', { name: k.label, id: a });
    }
    return {};
  }
  var code = function (n) { return encodeURIComponent(n); };
  function answer(path, m, b) {
    var p = path.split('/').map(decodeURIComponent), i;
    if (p[1] === 'apps' && !p[2]) return APPS.slice().sort().map(function (n) { return { name: n, label: n, code: n }; });
    if (p[1] === 'apps') { openApp(p[2]); return {}; }
    if (p[1] === 'icon' && p[2] === 'sheet') return sheet(p[3]);
    if (p[1] === 'key') return press(pc.keys[+p[2]]);
    if (p[1] === 'kit') { var k = window.KITS[p[2]].keys[+p[3]]; change('key', { name: k.label, id: k.action, kit: p[2] }); return {}; }
    if (p[1] === 'volume') { volume(b.level, b.muted); return {}; }
    if (p[1] === 'brightness') { light(b.levels); return {}; }
    if (p[1] === 'media') { if (p[2] === 'play') play(!pc.playing); else skip(p[2] === 'next' ? 1 : -1); return {}; }
    if (p[1] === 'island' && p[2] === 'media') { if (b.do === 'seek') { pc.pos = b.ms; pc.at = Date.now(); island(); } else if (b.do === 'toggle') play(!pc.playing); else skip(b.do === 'next' ? 1 : -1); return {}; }
    if (p[1] === 'island') { var n = pc.notes.filter(function (x) { return x.id === +p[3]; })[0]; pc.notes = pc.notes.filter(function (x) { return x !== n; }); if (p[4] === 'open' && n) openApp(n.app); island(); return {}; }
    if (p[1] === 'timer') {
      if (b.seconds) pc.timer = { total: b.seconds * 1000, end: Date.now() + b.seconds * 1000, runs: true, done: false };
      else if (b.seconds === 0) pc.timer = null;
      else if (pc.timer) { if (b.run) pc.timer.end = Date.now() + pc.timer.left; else pc.timer.left = pc.timer.end - Date.now(); pc.timer.runs = b.run; }
      island(); return {};
    }
    if (p[1] === 'sound') {
      if (b && b.output) { pc.out = b.output; stats(); }
      if (b && b.levels) for (i in b.levels) if (pc.apps[i]) pc.apps[i] = [b.levels[i], false];
      if (b && b.muted) for (i in b.muted) if (pc.apps[i]) pc.apps[i][1] = b.muted[i];
      return { outputs: outs.map(function (o) { return { id: o[0], name: o[1], of: o[2], kind: o[3], on: o[0] === pc.out }; }), apps: Object.keys(pc.apps).map(function (n) { return { code: n, name: n, icon: n, level: pc.apps[n][0], muted: pc.apps[n][1], playing: n === 'Music' && pc.playing }; }) };
    }
    if (p[1] === 'clips') {
      if (p[3] === 'paste') { var c = clips.filter(function (x) { return x.id === +p[2]; })[0]; type(c.text); }
      else if (p[3] === 'drop') clips = +p[2] ? clips.filter(function (x) { return x.id !== +p[2]; }) : [];
      return { on: true, list: clips };
    }
    if (p[1] === 'arrange') {
      var top = b.top.map(function (t) { return !t ? { kind: '', label: '' } : t.app ? app(t.app) : pc.keys[t.key]; });
      pc.keys = top.slice(0, 18).concat(pc.keys.slice(18, 30), top.slice(18)); pc.rev++; keys(); sent = {}; follow(); return { rev: pc.rev };
    }
    return {};
  }
  var real = window.fetch;
  window.fetch = function (path, o) {
    if (typeof path !== 'string' || path.charAt(0) !== '/') return real.apply(window, arguments);
    var b; try { b = o && o.body ? JSON.parse(o.body) : undefined; } catch (e) { }
    return new Promise(function (y) { setTimeout(y, 12); }).then(function () { return answer(path, o && o.method, b); }).then(function (r) { return { ok: true, json: function () { return Promise.resolve(r); } }; });
  };

  // ---- pictures ----
  var art = new Image(), ready = new Promise(function (y) { art.onload = y; }), pics = {}, S = 112;
  function draw(names) {
    var c = document.createElement('canvas'), rows = Math.max(1, Math.ceil(names.length / 16)); c.width = 16 * S; c.height = rows * S;
    var g = c.getContext('2d');
    names.forEach(function (n, i) { var a = APPS.indexOf(n); if (a >= 0) g.drawImage(art, a * S, 0, S, S, i % 16 * S, Math.floor(i / 16) * S, S, S); });
    return c;
  }
  function sheet(kind) {
    kind = kind.replace(/\W.*/, '');
    var names = kind === 'apps' ? APPS.slice().sort() : pc.keys.map(function (k) { return k.kind === 'app' ? k.label : ''; }), c, name = kind + pc.rev;
    return ready.then(function () { c = draw(names); pics['/icon/sheet/' + kind + '/' + name + '.png'] = c.toDataURL(); return { cols: 16, rows: Math.ceil(names.length / 16), name: name, have: names.map(function (n) { return n ? 1 : 0; }) }; });
  }
  function cover(n) {
    var s = SONGS[n], c = document.createElement('canvas'), g = c.getContext('2d'); c.width = c.height = 160;
    g.fillStyle = s[2]; g.fillRect(0, 0, 160, 160); g.fillStyle = '#fff3d6'; g.beginPath(); g.arc(112, 52, 22, 0, 7); g.fill();
    g.fillStyle = s[3]; g.beginPath(); g.moveTo(0, 118); g.lineTo(46, 74); g.lineTo(84, 112); g.lineTo(116, 88); g.lineTo(160, 126); g.lineTo(160, 160); g.lineTo(0, 160); g.fill();
    return c.toDataURL();
  }
  var src = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, 'src');
  Object.defineProperty(HTMLImageElement.prototype, 'src', {
    configurable: true, get: src.get, set: function (u) {
      var me = this, m = /^\/icon\/(kit|app|known|of|art)\/(.+)$/.exec(u), n;
      if (pics[u]) { src.set.call(me, pics[u]); return; }
      if (!m) { src.set.call(me, u); return; }
      n = decodeURIComponent(m[2]);
      if (m[1] === 'art') { src.set.call(me, cover(+n.slice(1))); return; }
      if (m[1] === 'kit') n = Object.keys(KIT).filter(function (a) { return KIT[a] === n; })[0];
      ready.then(function () { var c = document.createElement('canvas'); c.width = c.height = S; c.getContext('2d').drawImage(art, APPS.indexOf(n) * S, 0, S, S, 0, 0, S, S); src.set.call(me, c.toDataURL()); });
    }
  });
  art.src = 'apps.png';

  // ---- the touchpad and the keyboard ----
  function type(t) { if (front() !== 'Notes') openApp('Notes'); change('type', { text: t }); }
  var held = {}, shape = null, was = {}, hand = { most: 0 };
  function mouse(m) { if (pc.dark) change('wake'); tell('mouse', m); }
  // The real program works out much more than this. For the made-up PC, a few gestures are enough.
  function touch(f, t) {
    var on = {}, pad = [], dx = 0, dy = 0;
    function zone(x, y) { return !shape ? '' : ['left', 'right'].filter(function (n) { var r = shape[n]; return x >= r[0] && y >= r[1] && x < r[0] + r[2] && y < r[1] + r[3]; })[0] || ''; }
    f.forEach(function (c) {
      var o = was[c[0]], z = o ? o.z : zone(c[1], c[2]);
      if (!o && z) mouse({ b: z, on: true });
      on[c[0]] = { x: c[1], y: c[2], z: z };
      if (!z) { pad.push(c); if (o) { dx += c[1] - o.x; dy += c[2] - o.y; } }
    });
    for (var id in was) if (!on[id] && was[id].z) mouse({ b: was[id].z, on: false });
    if (pad.length && !hand.most) hand = { most: 0, since: t, far: 0, last: t };
    if (pad.length > hand.most) hand.most = pad.length;
    if (pad.length) {
      dx /= pad.length; dy /= pad.length; hand.far += Math.abs(dx) + Math.abs(dy);
      if (hand.far > 5 && (dx || dy)) {
        if (pad.length > 1) mouse({ w: [-dx / 34, -dy / 34] });
        else if (hand.most < 2) { var v = Math.sqrt(dx * dx + dy * dy) / Math.max(4, t - hand.last), g = Math.min(6, .8 + 2.4 * v); mouse({ m: [dx * g, dy * g] }); }
      }
      hand.last = t;
    } else if (hand.most) {
      if (hand.far <= 8 && t - hand.since < 280) { var b = hand.most > 1 ? 'right' : 'left'; mouse({ b: b, on: true }); mouse({ b: b, on: false }); }
      hand = { most: 0 };
    }
    was = on;
  }
  window.WebSocket = function (url) {
    var me = this; me.readyState = 0; me.close = function () { me.readyState = 3; };
    if (!/\/pad$/.test(url)) { setTimeout(function () { me.readyState = 3; }, 0); return; }
    setTimeout(function () { me.readyState = 1; if (me.onopen) me.onopen({}); }, 10);
    me.send = function (s) {
      var m = JSON.parse(s), k = m.k;
      if (m.shape) shape = m.shape;
      if (m.f) { touch(m.f, m.t); return; }
      if (!k) return;
      if (/^(shift|ctrl|alt|win)$/.test(k)) { held[k] = m.on; return; }
      if (!m.on) return;
      if (held.ctrl || held.alt || held.win) {
        if (held.win && k === 'd') press(act('desktop')); else if (k === 'Tab') press(act('switchapp')); else change('key', { name: (held.ctrl ? 'Ctrl ' : held.alt ? 'Alt ' : 'Win ') + k.toUpperCase() });
        return;
      }
      if (k.length === 1) type(k); else if (k === 'Space') type(' '); else if (k === 'Enter') type('\n'); else if (k === 'Backspace') type('\b'); else change('key', { name: k });
    };
  };
  Object.defineProperty(navigator, 'maxTouchPoints', { configurable: true, get: function () { return 5; } });

  // ---- orders from the page around it ----
  window.addEventListener('message', function (e) {
    var m = e.data || {};
    if (e.source !== parent || !m.demo) return;
    if (m.demo === 'open') openApp(m.name);
    else if (m.demo === 'close') { pc.open = pc.open.filter(function (n) { return n !== m.name; }); change('close'); }
    else if (m.demo === 'wake') { if (pc.dark) change('wake'); }
    else if (m.demo === 'hello') tell('hello');
    else if (m.demo === 'pad') { Clips.close(); Mouse.open(); }
    else if (m.demo === 'song') { Mouse.close(); if (pc.playing) skip(1); else play(true); }
    else if (m.demo === 'deck') Mouse.close();
    else if (m.demo === 'note') { Mouse.close(); var id = pc.notes.reduce(function (a, n) { return Math.max(a, n.id); }, 0) + 1; pc.notes = [{ id: id, app: 'Mail', icon: 'Mail', title: 'Harbour Prints', text: 'Your posters are ready to pick up', at: Date.now(), seq: id }].concat(pc.notes).slice(0, 5); island(); }
  });
  // Drawing and the PC's screen need a real PC.
  document.addEventListener('pointerdown', function (e) {
    if (!e.target.closest || !e.target.closest('#drawopen, #viewopen')) return;
    e.stopPropagation(); e.preventDefault(); U.toast('This one needs a real PC. The rest works here.', 3200);
  }, true);
})();
