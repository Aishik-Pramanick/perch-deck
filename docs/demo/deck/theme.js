/* Colours. The PC sends the Windows accent colour and light or dark; every shade on these screens is worked
   out here from that one colour, and checked, so text stays readable with any of them. */
var Theme = (function () {
  'use strict';
  function clamp(v, a, b) { return Math.max(a, Math.min(b, v)); }
  function lin(c) { c /= 255; return c <= .04045 ? c / 12.92 : Math.pow((c + .055) / 1.055, 2.4); }
  function gam(c) { return c <= .0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - .055; }
  function rgbOf(hex) { var n = parseInt(hex.slice(1), 16); return [n >> 16 & 255, n >> 8 & 255, n & 255]; }
  function toLch(hex) {
    var c = rgbOf(hex), r = lin(c[0]), g = lin(c[1]), b = lin(c[2]);
    var l = Math.cbrt(.4122214708 * r + .5363325363 * g + .0514459929 * b), m = Math.cbrt(.2119034982 * r + .6806995451 * g + .1073969566 * b), s = Math.cbrt(.0883024619 * r + .2817188376 * g + .6299787005 * b);
    var A = 1.9779984951 * l - 2.428592205 * m + .4505937099 * s, B = .0259040371 * l + .7827717662 * m - .808675766 * s;
    return { l: .2104542553 * l + .793617785 * m - .0040720468 * s, c: Math.sqrt(A * A + B * B), h: (Math.atan2(B, A) * 180 / Math.PI + 360) % 360 };
  }
  function raw(L, C, H) {
    var a = C * Math.cos(H * Math.PI / 180), b = C * Math.sin(H * Math.PI / 180);
    var l = Math.pow(L + .3963377774 * a + .2158037573 * b, 3), m = Math.pow(L - .1055613458 * a - .0638541728 * b, 3), s = Math.pow(L - .0894841775 * a - 1.291485548 * b, 3);
    return [4.0767416621 * l - 3.3077115913 * m + .2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - .3413193965 * s, -.0041960863 * l - .7034186147 * m + 1.707614701 * s];
  }
  // tone gives the strongest colour a screen can show at this lightness, up to the wanted strength.
  function tone(L, C, H) {
    var c, lo = 0, hi = C, i;
    function fits(v) { c = raw(L, v, H); return c.every(function (x) { return x > -.0005 && x < 1.0005; }); }
    if (!fits(C)) { for (i = 0; i < 14; i++) { var m = (lo + hi) / 2; if (fits(m)) lo = m; else hi = m; } fits(lo); }
    return '#' + c.map(function (x) { return ('0' + Math.round(clamp(gam(clamp(x, 0, 1)), 0, 1) * 255).toString(16)).slice(-2); }).join('');
  }
  function bright(hex) { var c = rgbOf(hex); return .2126 * lin(c[0]) + .7152 * lin(c[1]) + .0722 * lin(c[2]); }
  function contrast(a, b) { var x = bright(a), y = bright(b); return (Math.max(x, y) + .05) / (Math.min(x, y) + .05); }
  // readable moves a colour's lightness until it stands out enough from what is behind it.
  function readable(L, C, H, behind, want) {
    var step = bright(behind) > .2 ? -.01 : .01, hex = tone(L, C, H);
    while (contrast(hex, behind) < want && L > .02 && L < .99) { L += step; hex = tone(L, C, H); }
    return hex;
  }
  function clear(hex, a) { return 'rgba(' + rgbOf(hex).join(', ') + ', ' + a + ')'; }

  // Lighter shades lean a little towards yellow or cyan, whichever is nearer, as light itself does.
  function lean(H, by) {
    var best = 0, near = 999;
    [105, 200].forEach(function (t) { var d = ((t - H + 540) % 360) - 180; if (Math.abs(d) < near) { near = Math.abs(d); best = d; } });
    return H + (best < 0 ? -1 : 1) * Math.min(by, near);
  }

  function shades(look) {
    var a = toLch(look.accent), H = a.h, C = a.c < .02 ? a.c * .5 : a.c, k = Math.min(1, C / .15), t = {}; // k: how colourful the quiet parts may be
    if (look.light) {
      var L = clamp(a.l, .42, .62);
      t.bg = tone(.945, .020 * k, H); t.card = '#ffffff'; t.act = tone(.905, .042 * k, H); t.key = tone(.915, .030 * k, H);
      t.ink = tone(.24, .035 * k, H); t.soft = readable(.47, .040 * k, H, t.act, 4.7); t.date = readable(.38, .040 * k, H, t.bg, 4.7);
      t.accent = tone(L, C, H); t.low = tone(.83, C * .6, lean(H, 18)); t.high = tone(L, C, H); t.mid = tone((.83 + L) / 2 - .02, C, lean(H, 9)); t.edge = tone(.34, C * .7, H);
      t.glow = clear(tone(.72, C, H), .34); t.glow2 = clear(tone(.80, C * .8, H), .10); t.glow3 = clear(tone(.76, C * .9, H), .26);
      t.hair = clear(t.ink, .09); t.tick = 'rgba(255, 255, 255, .42)'; t.track = tone(.895, .026 * k, H); t.off = tone(.855, .028 * k, H); t.dim = tone(.76, .032 * k, H);
      t.mark = readable(L, C, H, t.act, 4.6); t.press = tone(.85, .055 * k, H); t.line = clear(t.mark, .5);
      t.flow = [clear(tone(.90, C * .35, H), 0), tone(.84, C * .6, lean(H, 14)), tone(.72, C, lean(H, 8)), tone(L, C, H)];
      t.islering = '#000000';
      t.hot = '#c4301c'; t.hotfill = '#c4301c'; t.hotink = '#ffffff';
      t.well = tone(.885, .024 * k, H); t.sheet = '#ffffff'; t.field = tone(.972, .010 * k, H);
    } else {
      var D = clamp(a.l, .53, .82);
      t.bg = tone(.115, .018 * k, H); t.card = tone(.185, .026 * k, H); t.act = tone(.235, .038 * k, H); t.key = tone(.265, .046 * k, H);
      t.ink = tone(.965, .012 * k, H); t.soft = tone(.765, .042 * k, H); t.date = tone(.885, .028 * k, H);
      t.accent = tone(D, C, H); t.low = tone(.33, C * .8, H); t.mid = tone(D, C, H); t.high = tone(Math.min(.90, D + .19), C * .85, lean(H, 18)); t.edge = tone(.95, .035 * k, lean(H, 18));
      t.glow = clear(tone(D, C, H), .42); t.glow2 = clear(tone(.38, C * .8, H), .20); t.glow3 = clear(tone(D - .06, C, H), .24);
      t.hair = clear(tone(.91, .045 * k, H), .08); t.tick = clear(tone(.10, .02 * k, H), .55); t.track = tone(.265, .046 * k, H); t.off = tone(.315, .052 * k, H); t.dim = tone(.42, .060 * k, H);
      t.mark = readable(.82, C * .75, lean(H, 12), t.act, 4.6); t.press = tone(.33, .070 * k, H); t.line = clear(t.mark, .55);
      t.flow = [clear(tone(.27, C * .7, H), 0), tone(.27, C * .7, H), t.mid, tone(Math.min(.90, D + .23), C * .7, lean(H, 18))];
      t.islering = tone(.34, .070 * k, H);
      t.hot = '#ff8f78'; t.hotfill = '#d23f24'; t.hotink = '#ffffff';
      t.well = t.field = tone(.15, .022 * k, H); t.sheet = tone(.225, .034 * k, H);
    }
    // the Draw button and other filled ones: whichever ink reads better, and enough of it
    var dark = tone(.14, .03 * k, H), white = contrast('#ffffff', t.accent) >= 4.6 || (look.light && contrast('#ffffff', t.accent) >= contrast(dark, t.accent) - 1);
    var F = toLch(t.accent);
    t.fill = white ? readable(F.l, F.c, H, '#ffffff', 4.6) : readable(Math.max(F.l, .62), F.c, H, dark, 4.6);
    t.fillink = white ? '#ffffff' : dark;
    t.lit = clear(t.ink, look.light ? .12 : .16); // laid over a pressed key
    t.markink = look.light ? '#ffffff' : dark;
    return t;
  }

  var root = document.documentElement, now = '', heard = [];
  var me = { is: null, set: set, shades: shades, contrast: contrast, change: function (f) { heard.push(f); if (me.is) f(me.is); } };
  function set(look) {
    if (!look || !/^#[0-9a-f]{6}$/.test(look.accent) || JSON.stringify(look) === now) return;
    now = JSON.stringify(look);
    var t = me.is = shades(look);
    for (var n in t) if (typeof t[n] === 'string') root.style.setProperty('--' + n, t[n]);
    root.style.colorScheme = look.light ? 'light' : 'dark';
    heard.forEach(function (f) { f(t); });
  }
  var given = null;
  try { given = JSON.parse(root.dataset.look); } catch (x) { }
  set(given || { accent: '#0078d4', light: false });
  return me;
})();
