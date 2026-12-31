/* The made up PC beside the tablet, and the small things of the page. */
(function () {
  'use strict';
  var $ = function (id) { return document.getElementById(id); }, make = function (t, c) { var e = document.createElement(t); if (c) e.className = c; return e; };
  var APPS = ['Files', 'Browser', 'Mail', 'Notes', 'Music', 'Calendar', 'Photo editor', 'Video editor', 'Spreadsheet', 'Terminal', 'Calculator', 'Camera', 'Maps', 'Chat', 'Weather', 'Clock', 'Settings', 'Store'];
  var SIZE = { Browser: [90, 40, 640, 430], Notes: [400, 110, 480, 370], Mail: [60, 70, 620, 400], Music: [470, 60, 400, 440], 'Photo editor': [40, 24, 880, 490], 'Video editor': [40, 24, 880, 490], Spreadsheet: [70, 40, 800, 450], Calculator: [560, 70, 300, 420], Terminal: [150, 90, 620, 370] };
  var frame = document.querySelector('#glass iframe'), desk = $('desk'), W = 960, H = 600;
  var still = matchMedia('(prefers-reduced-motion: reduce)').matches;

  // ---- the desktop ----
  desk.innerHTML = '<svg id="wall" viewBox="0 0 960 600" preserveAspectRatio="none"><rect width="960" height="600" fill="#2f73ff"/><circle cx="742" cy="168" r="66" fill="#ffc978"/><path d="M0 372L168 250 330 366 470 268 676 420 820 330 960 404V600H0z" fill="#1c55d6"/><path d="M0 470L214 372 420 482 640 392 960 500V600H0z" fill="#12399c"/></svg>';
  var room = make('div'), bar = make('div'), osd = make('div'), ptr, dim = make('i'), off = make('div'), flash = make('i');
  bar.id = 'bar'; osd.id = 'osd'; dim.id = 'dim'; off.id = 'off'; flash.id = 'flash';
  function face(el, n) { el.style.backgroundPosition = APPS.indexOf(n) / 17 * 100 + '% 0'; return el; }
  var pins = {}; ['Files', 'Browser', 'Mail', 'Notes', 'Music', 'Photo editor', 'Spreadsheet'].forEach(function (n) { pins[n] = face(make('i'), n); pins[n].dataset.app = n; bar.appendChild(pins[n]); });
  [room, bar, osd].forEach(function (e) { desk.appendChild(e); });
  desk.insertAdjacentHTML('beforeend', '<svg id="ptr" viewBox="0 0 34 34"><path d="M5 3l21 13-9.500 2.500L12 28z" fill="#fff" stroke="#10151f" stroke-width="2" stroke-linejoin="round"/></svg>');
  ptr = $('ptr'); [flash, dim, off].forEach(function (e) { desk.appendChild(e); });

  function b(x, y, w, h, c, more) { return '<i class="b" style="left:' + x + 'px;top:' + y + 'px;width:' + w + 'px;height:' + h + 'px;background:' + c + ';' + (more || '') + '"></i>'; }
  function lines(x, y, w, n, c) { var s = ''; for (var i = 0; i < n; i++) s += b(x, y + i * 26, w * [1, .86, .94, .6][i % 4], 12, c); return s; }
  var INSIDE = {
    Browser: function () { return b(20, 16, 600, 32, '#eef1f6', 'border-radius:16px') + b(20, 68, 372, 200, '#1f62ff') + b(48, 100, 190, 24, '#fff') + b(48, 138, 240, 12, '#a9c4ff') + b(48, 160, 200, 12, '#a9c4ff') + b(48, 200, 96, 32, '#ffc978') + b(412, 68, 208, 92, '#dfe8fb') + b(412, 176, 208, 92, '#ffe3b8') + lines(20, 292, 600, 4, '#e3e8f1'); },
    Mail: function () { var s = b(0, 0, 210, 400, '#f1f4f9', 'border-radius:0'); for (var i = 0; i < 5; i++) s += b(16, 18 + i * 66, 40, 40, ['#1f62ff', '#e8486a', '#17a398', '#ffc978', '#3b4fd8'][i], 'border-radius:50%') + b(68, 22 + i * 66, 110, 12, '#8c98ad') + b(68, 42 + i * 66, 126, 10, '#ccd4e1'); return s + b(236, 26, 260, 22, '#38445a') + lines(236, 72, 350, 8, '#dde3ed'); },
    Files: function () { var s = ''; for (var i = 0; i < 8; i++) s += b(28 + i % 4 * 140, 28 + (i >> 2) * 140, 92, 22, '#d99a22', 'border-radius:8px 8px 0 0;width:44px') + b(28 + i % 4 * 140, 40 + (i >> 2) * 140, 92, 60, '#f2b33d') + b(38 + i % 4 * 140, 112 + (i >> 2) * 140, 72, 10, '#c6cedb'); return s; },
    'Photo editor': function () { return b(0, 0, 62, 446, '#141927', 'border-radius:0') + [0, 1, 2, 3, 4, 5, 6].map(function (i) { return b(17, 20 + i * 44, 28, 28, i === 1 ? '#7fd1ff' : '#394461'); }).join('') + '<svg class="b" style="left:92px;top:28px;width:540px;height:390px" viewBox="0 0 540 390"><rect width="540" height="390" fill="#bfe0ff"/><circle cx="404" cy="104" r="46" fill="#fff1c9"/><path d="M0 268L120 150 244 262 340 184 540 320V390H0z" fill="#3d7f8f"/><path d="M0 330L190 246 372 344 540 282V390H0z" fill="#1d4f5e"/></svg><i class="b" id="round" style="left:300px;top:190px;width:60px;height:60px;border:3px solid #fff;border-radius:50%"></i>' + b(660, 0, 220, 446, '#141927', 'border-radius:0') + '<div id="layers"></div>'; },
    'Video editor': function () { return b(250, 20, 380, 214, '#ff8a5c') + b(250, 160, 380, 74, '#5b2a86', 'border-radius:0 0 8px 8px') + b(500, 54, 50, 50, '#fff3d6', 'border-radius:50%') + [0, 1, 2].map(function (r) { return [0, 1, 2, 3].map(function (c) { return b(24 + c * 210 + r * 34, 268 + r * 54, 190 - r * 22, 44, ['#6d4bd8', '#2f9fd0', '#2fa66a'][r]); }).join(''); }).join('') + b(396, 254, 4, 180, '#fff', 'border-radius:0'); },
    Spreadsheet: function () { var s = b(0, 0, 800, 36, '#e6f4ec', 'border-radius:0'); for (var i = 0; i < 9; i++) s += b(0, 36 + i * 41, 800, 1, '#dbe2ec', 'border-radius:0') + b(16, 52 + i * 41, 100, 11, '#8c98ad') + b(180, 52 + i * 41, 60 + i * 37 % 50, 11, '#c6cedb') + b(320, 52 + i * 41, 50 + i * 53 % 60, 11, '#c6cedb'); return s + [90, 150, 120, 210, 260].map(function (h, i) { return b(480 + i * 56, 370 - h, 38, h, i === 4 ? '#0f7a4a' : '#8fd0ae'); }).join(''); },
    Music: function () { return '<i class="b" id="cover" style="left:80px;top:26px;width:240px;height:240px;border-radius:16px;overflow:hidden"></i><div id="tune" style="position:absolute;left:20px;right:20px;top:284px;text-align:center;font-weight:600;font-size:22px"></div>' + b(60, 350, 280, 8, '#dde3ed'); },
    Terminal: function () { return '<div style="font-size:22px;line-height:34px;color:#9cf0b0">perch<br>one cable, no network<br>ready</div>'; },
    Calculator: function () { var s = '<div style="text-align:right;font-size:44px;font-weight:600;line-height:52px">42</div>'; for (var i = 0; i < 16; i++) s += b(16 + i % 4 * 68, 92 + (i >> 2) * 68, 60, 60, i % 4 === 3 ? '#1f62ff' : '#eef1f6'); return s; }
  };
  function inside(n) { return INSIDE[n] ? INSIDE[n]() : '<i style="position:absolute;left:50%;top:50%;width:120px;height:120px;margin:-60px;background:url(demo/apps.png) ' + APPS.indexOf(n) / 17 * 100 + '% 0/1800% 100%"></i>'; }
  var wins = {}, z = 1, layers = 2, round = 60, text = 'Shopping\nPaper, ink, two frames\n';
  function win(n) {
    if (wins[n]) return wins[n];
    var s = SIZE[n] || [200 + APPS.indexOf(n) * 9, 50 + APPS.indexOf(n) * 5, 520, 380], w = wins[n] = make('div', 'win new' + (/editor|Terminal/.test(n) ? ' dark' : ''));
    w.style.left = s[0] + 'px'; w.style.top = s[1] + 'px'; w.style.width = s[2] + 'px'; w.style.height = s[3] + 'px'; w.dataset.app = n; w.at = s.slice();
    w.innerHTML = '<header><span></span><s></s></header><main>' + (n === 'Notes' ? '<pre></pre>' : inside(n)) + '</main>'; w.querySelector('span').textContent = n;
    if (n !== 'Notes' && INSIDE[n] && !/Terminal|Calculator/.test(n)) w.querySelector('main').style.padding = 0;
    room.appendChild(w); if (n === 'Notes') write(); if (n === 'Photo editor') paint(); w.offsetWidth; w.classList.remove('new');
    return w;
  }
  function write() { if (wins.Notes) { var p = wins.Notes.querySelector('pre'); p.textContent = text; p.parentNode.scrollTop = 1e6; } }
  function paint() {
    var l = $('layers'); if (!l) return;
    l.innerHTML = ''; for (var i = 0; i < Math.min(7, layers); i++) l.insertAdjacentHTML('beforeend', b(676, 20 + i * 54, 188, 44, i ? '#2a3350' : '#3b5fae') + b(686, 28 + i * 54, 40, 28, i ? '#5a6788' : '#bfe0ff'));
    $('round').style.transform = 'scale(' + round / 60 + ')';
  }
  function song(s) { if (!wins.Music || !s) return; $('tune').textContent = s[0]; $('cover').innerHTML = '<svg viewBox="0 0 160 160"><rect width="160" height="160" fill="' + s[2] + '"/><circle cx="112" cy="52" r="22" fill="#fff3d6"/><path d="M0 118L46 74 84 112 116 88 160 126V160H0z" fill="' + s[3] + '"/></svg>'; }
  var osdEnd;
  function show(t, level) { osd.textContent = t; if (level !== undefined) osd.insertAdjacentHTML('beforeend', '<u><i style="transform:scaleX(' + level / 100 + ')"></i></u>'); osd.classList.add('on'); clearTimeout(osdEnd); osdEnd = setTimeout(function () { osd.classList.remove('on'); }, 1500); }

  // ---- what the tablet did ----
  var now = null;
  function arrange(m) {
    now = m;
    m.open.slice().reverse().forEach(function (n) { win(n).style.zIndex = z++; });
    for (var n in wins) { var gone = m.hidden || m.open.indexOf(n) < 0; wins[n].classList.toggle('gone', gone); if (m.open.indexOf(n) < 0) (function (n, w) { delete wins[n]; setTimeout(function () { w.remove(); }, 400); })(n, wins[n]); }
    for (n in pins) pins[n].classList.toggle('on', m.open.indexOf(n) >= 0);
    dim.style.opacity = (1 - m.lights[1] / 100) * .72; $('shade').style.opacity = (1 - m.lights.tablet / 100) * .6;
    off.style.opacity = m.dark ? 1 : 0; song(m.song);
  }
  function travel() { // a small light runs along the cable with every tap
    var c = $('cable'), p = c.children[1]; if (still) return;
    c.classList.remove('go'); p.style.strokeDashoffset = 24; p.getBoundingClientRect(); c.classList.add('go'); p.style.strokeDashoffset = -p.getTotalLength();
  }
  addEventListener('message', function (e) {
    var m = e.data || {};
    if (e.source !== frame.contentWindow || !m.perch) return;
    arrange(m);
    if (m.perch !== 'mouse' && m.perch !== 'hello') travel();
    if (m.perch === 'volume') show(m.muted ? 'Muted' : 'Volume ' + m.vol, m.muted ? 0 : m.vol);
    if (m.perch === 'media') show(m.playing ? m.song[0] : 'Paused');
    if (m.perch === 'dark') off.textContent = { sleep: 'Asleep', shutdown: 'Off' }[m.name] || '';
    if (m.perch === 'type') { if (m.text === '\b') text = text.slice(0, -1); else text += m.text; text = text.slice(-600); write(); }
    if (m.perch === 'mouse') mouse(m);
    if (m.perch === 'key') {
      if (m.id === 'screenshot' && !still) flash.animate([{ opacity: .9 }, { opacity: 0 }], { duration: 400, easing: 'cubic-bezier(.22, 1, .36, 1)' });
      if (m.id === 'lock') { off.textContent = 'Locked'; off.style.opacity = 1; setTimeout(function () { if (now && !now.dark) off.style.opacity = 0; }, 1600); }
      if (m.id === 'newlayer' || m.id === 'copylayer') layers = Math.min(7, layers + 1); if (m.id === 'mergelayer') layers = Math.max(1, layers - 1);
      if (m.id === 'brushmore') round = Math.min(200, round * 1.25); if (m.id === 'brushless') round = Math.max(16, round / 1.25);
      paint(); show(m.name);
    }
  });
  function order(o) { frame.contentWindow.postMessage(o, '*'); }

  // ---- the pointer that the touchpad moves ----
  var at = [560, 330], drag = null, hides;
  function under(x, y) {
    if (y > H - 64) { for (var n in pins) { var p = pins[n]; if (x >= p.offsetLeft && x <= p.offsetLeft + 48) return { app: n, pin: true }; } return {}; }
    if (!now || now.hidden) return {};
    for (var i = 0; i < now.open.length; i++) { var w = wins[now.open[i]], r = w && w.at; if (r && x >= r[0] && x <= r[0] + r[2] && y >= r[1] && y <= r[1] + r[3]) return { app: now.open[i], x: y < r[1] + 44 && x > r[0] + r[2] - 44, top: y < r[1] + 44 }; }
    return {};
  }
  function click(on) {
    var u = under(at[0], at[1]);
    if (!on) { drag = null; return; }
    if (u.pin || u.app && !u.x) order({ demo: 'open', name: u.app });
    if (u.x) order({ demo: 'close', name: u.app });
    if (u.top && !u.x) drag = wins[u.app];
  }
  function mouse(m) {
    ptr.classList.add('on'); clearTimeout(hides); hides = setTimeout(function () { ptr.classList.remove('on'); }, 6000);
    if (m.m) {
      var x = Math.max(0, Math.min(W - 6, at[0] + m.m[0])), y = Math.max(0, Math.min(H - 6, at[1] + m.m[1]));
      if (drag) { drag.at[0] += x - at[0]; drag.at[1] += y - at[1]; drag.style.left = drag.at[0] + 'px'; drag.style.top = drag.at[1] + 'px'; }
      at = [x, y]; ptr.style.transform = 'translate(' + (x - 5) + 'px,' + (y - 3) + 'px)';
    }
    if (m.b === 'left') click(m.on);
    if (m.c === 'right' || m.b === 'right' && m.on) show('Right click');
    if (m.w && now && now.open[0] && wins[now.open[0]]) wins[now.open[0]].querySelector('main').scrollTop += m.w[1] * 60;
  }
  mouse({ m: [0, 0] }); ptr.classList.remove('on');

  // ---- sizes, and the cable between the two ----
  function fit() {
    frame.style.transform = 'scale(' + $('glass').clientWidth / 1280 + ')'; desk.style.transform = 'scale(' + $('screen').clientWidth / W + ')';
    var s = $('stage').getBoundingClientRect(), a = $('foot').getBoundingClientRect(), t = $('tablet').getBoundingClientRect(), c = $('cable').children, d, x, y, turn = '';
    if (t.left > a.right) { x = t.left - s.left; y = t.top - s.top + t.height * .8; var x0 = a.right - s.left - 24, y0 = a.top - s.top + 4, g = x - 30; d = 'M' + x0 + ' ' + y0 + 'H' + (g - 20) + 'Q' + g + ' ' + y0 + ' ' + g + ' ' + (y0 - 20) + 'V' + (y + 12) + 'Q' + g + ' ' + y + ' ' + (g + 12) + ' ' + y; c[2].setAttribute('x', x - 20); c[2].setAttribute('y', y - 8); }
    else { x = t.left - s.left + t.width / 2; d = 'M' + x + ' ' + (a.bottom - s.top) + 'V' + (t.top - s.top - 6); c[2].setAttribute('x', x - 12); c[2].setAttribute('y', t.top - s.top - 12); }
    c[0].setAttribute('d', d); c[1].setAttribute('d', d);
  }
  addEventListener('resize', fit); addEventListener('load', fit); fit(); if (window.ResizeObserver) new ResizeObserver(fit).observe($('stage'));
  frame.addEventListener('load', function () { order({ demo: 'hello' }); }); order({ demo: 'hello' });

  Array.prototype.forEach.call(document.querySelectorAll('#tries button'), function (x) {
    x.addEventListener('click', function () { order({ demo: 'wake' }); if (x.dataset.do !== 'pad') order({ demo: 'deck' }); order({ demo: x.dataset.do, name: x.dataset.name }); if (x.dataset.do === 'pad' && !still) show('Now drag on the tablet'); });
  });

  // ---- the bar and the menu ----
  var menu = $('menu'), panel = $('panel');
  function toggle(on) { menu.setAttribute('aria-expanded', on); panel.hidden = !on; document.body.style.overflow = on ? 'hidden' : ''; }
  menu.onclick = function () { toggle(panel.hidden); }; panel.onclick = function (e) { if (e.target.closest('a')) toggle(false); };
  addEventListener('keydown', function (e) { if (e.key === 'Escape' && !panel.hidden) { toggle(false); menu.focus(); } });
  var links = {}; Array.prototype.forEach.call(document.querySelectorAll('.links a[href^="#"]'), function (a) { links[a.getAttribute('href').slice(1)] = a; });

  // ---- things that appear on the way down ----
  var line = $('tagline'); line.innerHTML = line.textContent.split(' ').map(function (w) { return '<span' + (still ? ' class="on"' : '') + '>' + w + '</span>'; }).join(' ');
  if (window.IntersectionObserver) {
    var words = new IntersectionObserver(function (l) { l.forEach(function (e) { if (e.isIntersecting) { var i = Array.prototype.indexOf.call(line.children, e.target); setTimeout(function () { e.target.classList.add('on'); }, i * 70); words.unobserve(e.target); } }); }, { rootMargin: '0px 0px -30% 0px' });
    Array.prototype.forEach.call(line.children, function (s) { words.observe(s); });
    var seen = new IntersectionObserver(function (l) { l.forEach(function (e) { if (e.isIntersecting) { e.target.classList.add('in'); seen.unobserve(e.target); } }); }, { rootMargin: '0px 0px -8% 0px' });
    Array.prototype.forEach.call(document.querySelectorAll('.feats article, #setup li, #trust li, #features h2, #setup h2'), function (s) { s.classList.add('reveal'); seen.observe(s); });
    var here = new IntersectionObserver(function (l) { l.forEach(function (e) { var a = links[e.target.id]; if (a) { if (e.isIntersecting) a.setAttribute('aria-current', 'true'); else a.removeAttribute('aria-current'); } }); }, { rootMargin: '-45% 0px -50% 0px' });
    for (var id in links) if ($(id)) here.observe($(id));
  } else Array.prototype.forEach.call(line.children, function (s) { s.classList.add('on'); });
})();
