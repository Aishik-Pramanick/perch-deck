/* The sound panel: what the PC plays through, and how loud each app is. It covers the keys and leaves the
   volume beside it free. */
var Mixer = (function () {
  'use strict';
  var $ = U.$, text = U.text, toggle = U.toggle, make = U.make, pressable = U.pressable;
  var open = false, timer, idle, rows = [], outs = [], sig = '', hold = 0;

  var chip = $('mixopen');
  chip.innerHTML = glyph('mixer') + '<span>Sound</span>';
  function output(name) { text(chip.lastChild, name || 'Sound'); }
  $('mixclose').innerHTML = glyph('x');
  pressable(chip, function () { show(!open); });
  pressable($('mixclose'), function () { show(false); });

  function awake() { clearTimeout(idle); if (open) idle = setTimeout(function () { show(false); }, 90000); }
  document.addEventListener('pointerdown', awake);
  function show(on) {
    if (on === open) return;
    open = on; clearTimeout(timer);
    U.busy(260);
    toggle($('mixer'), 'open', on); $('mixer').setAttribute('aria-hidden', !on); chip.setAttribute('aria-expanded', on);
    awake();
    if (on) load();
  }
  function load() {
    clearTimeout(timer);
    fetch('/sound').then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j; }); })
      .then(function (s) { if (open) U.calm('mixer', function () { paint(s); }); }, function (e) { if (open) { U.oops(e); show(false); } })
      .then(function () { if (open) timer = setTimeout(load, 1000); });
  }
  function busy() { return rows.some(function (r) { return r.slide.busy; }) || Date.now() < hold; }

  function paint(s) {
    var now = JSON.stringify(s.outputs);
    if (now !== outs.sig) { outs = s.outputs; outs.sig = now; paintOuts(); }
    if (busy()) return;
    var next = JSON.stringify(s.apps.map(function (a) { return [a.code, a.name, a.icon]; }));
    if (next !== sig) { sig = next; build(s.apps); }
    s.apps.forEach(function (a, i) { put(rows[i], a.level, a.muted); });
  }
  function paintOuts() {
    var box = $('outs');
    box.innerHTML = '';
    outs.forEach(function (o) {
      var b = make('button', 'out'), t = make('span'), n = make('b'), of = make('small');
      b.type = 'button'; b.setAttribute('aria-pressed', o.on);
      n.textContent = o.name; of.textContent = o.of; t.appendChild(n); t.appendChild(of);
      b.innerHTML = glyph(o.kind); b.appendChild(t);
      pressable(b, function () {
        if (o.on) return;
        Array.prototype.forEach.call(box.children, function (c) { c.setAttribute('aria-pressed', c === b); });
        outs.sig = ''; say(o);
        U.post('/sound', { output: o.id }).catch(U.oops).then(load);
      });
      box.appendChild(b);
    });
    say(outs.filter(function (o) { return o.on; })[0]);
    if (!outs.length) { var p = make('p', 'quiet'); p.textContent = 'Windows has no speakers or headphones right now.'; box.appendChild(p); }
  }

  function say(o) {
    var t = !o ? '' : o.kind === 'both' ? 'The tablet is a moment behind the PC. If you hear an echo, choose one of the two.' : o.kind === 'tablet' ? 'Your PC’s speaker is silent and comes back when you choose it, or when the tablet is unplugged.' : '';
    $('outsay').hidden = !t; text($('outsay'), t);
  }

  var send = U.sender('/sound', function (v) { return { levels: v }; }, function () { hold = Date.now() + 700; });
  function build(apps) {
    var box = $('mixapps');
    box.innerHTML = '';
    rows = apps.map(function (a) {
      var el = make('div', 'vol'), mute = make('button'), pic, name = make('span'), num = make('em'), bar = make('div', 'bar'), top = make('p');
      if (a.code === 'tablet') { pic = tile(a.name, 'tablet'); }
      else if (a.icon) { pic = make('img'); pic.alt = ''; pic.onerror = function () { if (pic.parentNode) pic.parentNode.replaceChild(tile(a.name, 'app'), pic); }; pic.src = '/icon/known/' + a.icon; }
      else pic = tile(a.name, 'sound');
      mute.type = 'button'; name.textContent = a.name;
      bar.setAttribute('role', 'slider'); bar.tabIndex = 0; bar.setAttribute('aria-label', a.name + ' volume'); bar.setAttribute('aria-valuemin', 0); bar.setAttribute('aria-valuemax', 100);
      bar.appendChild(make('i')); top.appendChild(name); top.appendChild(num);
      [pic, top, bar, mute].forEach(function (e) { el.appendChild(e); });
      box.appendChild(el);
      var me = { el: el, num: num, mute: mute, name: a.name, level: 0, muted: null };
      me.slide = U.slider(bar, function () { return me.level; }, function (v) {
        var o = {}; v = U.limit(v);
        if (v === me.level && !me.muted) return;
        hold = Date.now() + 1500;
        if (me.muted) silence(me, a.code, false);
        put(me, v, false); o[a.code] = v; send(o);
      });
      pressable(mute, function () { hold = Date.now() + 900; var m = !me.muted; put(me, me.level, m); silence(me, a.code, m); });
      return me;
    });
    if (!apps.length) { var p = make('p', 'quiet'); p.textContent = 'No app is using sound right now. They show up here as soon as they do.'; box.appendChild(p); }
  }
  function silence(me, code, on) { var o = {}; o[code] = on; U.post('/sound', { muted: o }).catch(U.oops); }
  function put(r, level, muted) {
    if (r.level !== level || r.muted === null) { r.level = level; r.slide.show(level); }
    text(r.num, muted ? 'Muted' : level + '%');
    if (r.muted === muted) return;
    r.muted = muted;
    toggle(r.el, 'muted', muted); toggle(r.mute, 'lit', muted);
    r.mute.innerHTML = glyph(muted ? 'mute' : 'sound');
    r.mute.setAttribute('aria-pressed', muted); r.mute.setAttribute('aria-label', 'Mute ' + r.name);
  }
  return { output: output, close: function () { show(false); } };
})();
