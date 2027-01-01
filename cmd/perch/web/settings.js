(function () {
  'use strict';
  const $ = id => document.getElementById(id), all = (q, r) => [...(r || document).querySelectorAll(q)];
  const headers = { 'X-PC-Deck': '1', 'Content-Type': 'application/json' };
  const TOP = 18, SMALL = 12, MAX = 9; // keys on a page, the small ones below every page, and pages
  const make = (tag, props, ...inside) => { const e = Object.assign(document.createElement(tag), props); e.append(...inside); return e; };

  async function api(method, path, body) {
    let r;
    try { r = await fetch(path, { method, headers: method === 'GET' ? {} : headers, body: body === undefined ? undefined : JSON.stringify(body) }); }
    catch (e) { throw new Error('Perch isn’t running. Start it, and this window goes on by itself.'); }
    const j = await r.json();
    if (!r.ok) throw new Error(j.error);
    return j;
  }

  // ---- a word at the bottom, with a way back ----
  let toastEnd;
  function toast(text, undo) {
    clearTimeout(toastEnd);
    $('toast').firstElementChild.textContent = text;
    $('toast').classList.toggle('lone', !undo);
    $('toast').lastElementChild.hidden = !undo;
    $('toast').lastElementChild.onclick = () => { hush(); undo(); };
    $('toast').hidden = false;
    toastEnd = setTimeout(hush, undo ? 7000 : 5000);
  }
  function hush() { clearTimeout(toastEnd); $('toast').hidden = true; }

  // ---- the menu ----
  const views = all('.view').map(v => v.id);
  all('#rail [data-g]').forEach(a => a.insertAdjacentHTML('afterbegin', glyph(a.dataset.g)));
  function show() {
    const v = views.includes(location.hash.slice(1)) ? location.hash.slice(1) : 'keys';
    views.forEach(id => { $(id).hidden = id !== v; });
    all('#rail a[data-g]').forEach(a => a.getAttribute('href') === '#' + v ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current'));
    document.querySelector('main').scrollTop = 0; scrollTo(0, 0);
    if (v === 'drawing') padSize();
    if (last) showNotice(last);
  }
  addEventListener('hashchange', show);

  // ---- keys ----
  let keys = [], groups = [], actions = [], folders = [], follow = [], outputs = [], keysRev = -1, sel = 0, page = 0, apps = null, rev = Date.now(), recording = false;
  // What the panel is busy with: null for the key itself, { step: n } while a step is chosen, or { page: n }
  // while an app is chosen that opens that page.
  let task = null;
  let kits = [], kitSig = '', kit = null; // ready-made pages, and the one that is shown here
  const isWeb = t => /^https?:/i.test(t);
  // Programs that Windows opens by a short name, and what the Start menu calls them.
  const SHORT = { 'explorer.exe': 'File Explorer', 'calc.exe': 'Calculator', 'notepad.exe': 'Notepad', 'taskmgr.exe': 'Task Manager', 'ms-settings:': 'Settings', 'mspaint.exe': 'Paint', 'cmd.exe': 'Command Prompt' };
  const folderName = t => (folders.find(f => f.target.toLowerCase() === t.toLowerCase()) || { label: '' }).label;
  const pages = () => 1 + (keys.length - TOP - SMALL) / TOP;
  const first = p => p ? SMALL + p * TOP : 0; // where a page begins in the list
  const EMPTY = { kind: '', target: '', label: '' };
  const signOf = k => !k.kind ? 'plus' : k.kind === 'action' ? k.target : k.kind === 'sound' ? (outputs.find(o => o.id === k.target) || { kind: 'speaker' }).kind : { text: 'text', steps: 'steps', wait: 'timer' }[k.kind] || 'hotkey';
  function art(k, src) {
    const line = () => make('i', { innerHTML: glyph(signOf(k)) });
    if (k.kind === 'app' || k.kind === 'open' || k.kind === 'steps') {
      const im = make('img', { alt: '', draggable: false });
      im.onerror = () => im.replaceWith(k.kind === 'steps' ? line() : tile(k.label, isWeb(k.target) ? '' : 'app'));
      im.src = src; return im;
    }
    return line();
  }
  const stepsOf = k => k.kind === 'steps' ? JSON.parse(k.target) : k.kind ? [{ ...k }] : [];
  const oneLine = s => s.replace(/\s+/g, ' ').trim();
  function describe(k) {
    if (!k.kind) return 'Choose what it does';
    if (k.kind === 'app') return 'Opens this app';
    if (k.kind === 'action') { const a = actions.find(a => a.id === k.target); return a && a.group.inFront ? 'Works in ' + a.group.name : a && a.group.tablet ? 'Opens on the tablet' : 'PC action'; }
    if (k.kind === 'hotkey') return 'Presses ' + k.target;
    if (k.kind === 'text') return 'Pastes “' + oneLine(k.target) + '”';
    if (k.kind === 'sound') return 'Plays through it';
    if (k.kind === 'steps') { const n = stepsOf(k).length; return n + (n === 1 ? ' step' : ' steps'); }
    return 'Opens ' + (SHORT[k.target.toLowerCase()] || folderName(k.target) || (isWeb(k.target) ? k.target.replace(/^https?:\/\/(www\.)?/i, '').replace(/\/$/, '') : k.target));
  }

  function drawPages() {
    const tab = (html, name, run) => { const b = make('button', { type: 'button', innerHTML: html, title: name, onclick: run }); b.setAttribute('aria-label', name); return b; };
    const list = [];
    for (let p = 0; p < pages(); p++) {
      const mine = follow.filter(f => f.page === p), names = mine.map(f => f.name).join(', ');
      const b = tab(pages() > 1 ? String(p + 1) : 'Page 1', `Page ${p + 1}` + (names ? `, shown with ${names}` : ''), () => { page = p; pick(first(p)); });
      mine.slice(0, 2).forEach(f => b.append(face(f)));
      b.setAttribute('aria-pressed', p === page && !kit);
      let wait; // a key that is held over a page's number goes there
      b.ondragover = e => { e.preventDefault(); if (p !== page && !wait) { b.classList.add('drop'); wait = setTimeout(() => { page = p; drawGrid(); }, 450); } };
      b.ondragleave = () => { clearTimeout(wait); wait = 0; b.classList.remove('drop'); };
      list.push(b);
    }
    if (pages() < MAX) list.push(Object.assign(tab(glyph('plus'), 'Add a page', () => { page = pages(); store(keys.concat(Array.from({ length: TOP }, () => ({ ...EMPTY }))), first(page)); }), { className: 'side' }));
    if (page > 0 && !kit) list.push(Object.assign(tab(glyph('bin'), `Remove page ${page + 1}`, () => {
      const next = keys.slice(), gone = page; next.splice(first(page), TOP); page--;
      store(next, first(page), `Page ${gone + 1} removed`, follow.filter(f => f.page !== gone).map(f => f.page > gone ? { ...f, page: f.page - 1 } : f));
    }), { className: 'side' }));
    kits.filter(k => k.have && !k.own).forEach((k, i) => {
      const b = tab('', `${k.name}, a ready-made page` + (k.on ? '' : ' (off)'), () => showKit(k));
      b.append(face(k)); b.className = 'made' + (i ? '' : ' first') + (k.on ? '' : ' off'); b.setAttribute('aria-pressed', kit === k);
      list.push(b);
    });
    $('pagebar').replaceChildren(...list);
  }
  // ---- ready-made pages ----
  function showKit(k) { kit = k; task = null; stopRecording(); drawGrid(); }
  function drawKit() {
    $('panel').hidden = !!kit; $('kit').hidden = !kit; $('follow').hidden = !!kit;
    $('deskhint').textContent = kit ? 'The two lower rows are your own ones, as on every page.' : 'The two lower rows stay on every page. Drag a key to move it.';
    if (!kit) return;
    $('kitpic').replaceChildren(face(kit)); $('kitname').textContent = kit.name;
    $('kitsay').textContent = `Show it while ${kit.name} is in front`; $('kiton').checked = kit.on;
    $('kitmore').textContent = `The keys press ${kit.name}’s usual shortcuts. When you go to another app, your own page comes back.`;
  }
  $('kiton').onchange = async () => { const k = kit; k.on = $('kiton').checked; drawPages(); try { await api('POST', '/kits', { id: k.id, on: k.on }); } catch (e) { toast(e.message); } refresh(); };
  $('kitown').onclick = async () => {
    const k = kit;
    if (pages() >= MAX) { toast(`All ${MAX} pages are taken. Remove one first.`); return; }
    kit = null; page = pages();
    const ok = await store(keys.concat(k.keys.map(o => ({ ...o }))), first(page), `Page ${page + 1} is yours, and shows whenever you use ${k.name}`, follow.concat({ page, match: k.match, name: k.app || k.name, icon: k.icon, code: k.code }));
    if (ok) refresh(); else showKit(k);
  };

  // ---- pages that open with an app ----
  const face = f => { const im = make('img', { alt: '', src: '/icon/known/' + f.code, draggable: false }); im.onerror = () => im.replaceWith(tile(f.name, 'app')); return im; };
  const bare = list => list.map(({ page, match, name, icon }) => ({ page, match, name, icon }));
  function drawFollow() {
    const mine = follow.filter(f => f.page === page);
    $('followsay').textContent = `Show page ${page + 1} whenever I use`;
    $('fronts').replaceChildren(...mine.map(f => {
      const x = make('button', { type: 'button', innerHTML: glyph('x'), title: `Don’t show page ${page + 1} for ${f.name} any more`, onclick: () => store(keys, sel, `${f.name} no longer shows page ${f.page + 1}`, follow.filter(o => o !== f)) });
      x.setAttribute('aria-label', x.title);
      return make('span', { className: 'chip' }, face(f), make('b', { textContent: f.name }), x);
    }), make('button', { type: 'button', textContent: mine.length ? 'Add' : 'Choose an app', onclick: () => begin({ page }) }), ...(mine.length ? [] : [make('small', { textContent: 'The tablet then turns to this page by itself.' })]));
  }
  async function open(f) {
    const was = follow.find(o => o.match.toLowerCase() === f.match.toLowerCase()), p = task.page;
    const next = follow.filter(o => o !== was).concat({ page: p, match: f.match, name: f.name, icon: f.icon, code: f.code });
    task = null;
    store(keys, sel, `The tablet shows page ${p + 1} whenever you use ${f.name}`, next);
  }

  let dragged = null;
  function drawGrid() {
    drawPages(); drawFollow(); drawKit();
    const at = first(page), shown = (kit ? [] : [...Array(TOP).keys()].map(i => at + i)).concat([...Array(SMALL).keys()].map(i => TOP + i));
    const back = $('grid').contains(document.activeElement);
    const made = kit ? kit.keys.map(k => make('button', { type: 'button', disabled: true }, art(k), make('span', { textContent: k.label }))) : [];
    $('grid').replaceChildren(...made, ...shown.map(i => {
      const k = keys[i], b = make('button', { type: 'button', draggable: !!k.kind, className: k.kind ? '' : 'blank' }, art(k, `/icon/${i}?r=${rev}`), make('span', { textContent: k.kind ? k.label : 'Empty' }));
      b.setAttribute('aria-pressed', i === sel && !kit); b.dataset.i = i;
      b.onclick = () => pick(i, true);
      b.ondragstart = e => { dragged = i; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', k.label); };
      b.ondragend = () => { dragged = null; };
      b.ondragover = e => { if (dragged === null) return; e.preventDefault(); b.classList.add('over'); };
      b.ondragleave = () => b.classList.remove('over');
      b.ondrop = e => {
        e.preventDefault(); b.classList.remove('over');
        if (dragged === null || dragged === i) return;
        const next = keys.slice(); [next[dragged], next[i]] = [next[i], next[dragged]]; dragged = null;
        store(next, i, 'Key moved');
      };
      return b;
    }));
    if (back) { const b = $('grid').querySelector(`[data-i="${sel}"]`); if (b) b.focus({ preventScroll: true }); }
  }
  const sortOf = k => k.kind === 'open' ? (/\.(exe|lnk)$|^ms-/i.test(k.target) ? 'app' : 'link') : { action: 'action', sound: 'action', hotkey: 'hotkey', text: 'text', steps: 'steps', wait: 'wait' }[k.kind] || 'app';
  const opens = (k, a) => k.kind === 'app' ? k.target === a.id : k.kind === 'open' && SHORT[k.target.toLowerCase()] === a.name;
  function pick(i, byHand) {
    sel = i; task = null; kit = null; stopRecording();
    $('search').value = '';
    if (keys[i].kind || !byHand) sortBy(sortOf(keys[i]));
    drawGrid(); drawHead(); drawFound(true);
  }
  function drawHead() {
    const k = keys[sel];
    $('pic').replaceChildren(art(k, `/icon/${sel}?r=${rev}`));
    $('label').value = k.label; $('label').disabled = !k.kind; $('label').placeholder = 'Empty key';
    $('what').textContent = describe(k); $('what').title = k.kind === 'open' ? k.target : '';
    $('name').title = k.kind ? 'Click to change the name' : '';
    $('clear').hidden = !k.kind || !!task;
    $('head').hidden = !!task && task.page !== undefined;
    $('task').hidden = !task;
    if (task) $('taskname').textContent = task.page === undefined ? `Step ${task.step + 1}` : `Show page ${task.page + 1} whenever I use`;
    $('sortsteps').hidden = !!task; $('sortwait').hidden = !task;
  }
  function begin(t) { // the panel turns to something else for a moment
    task = t; stopRecording(); $('search').value = '';
    const now = t.step === undefined ? null : stepsOf(keys[sel])[t.step];
    if (t.step !== undefined) sortBy(now ? sortOf(now) : 'app');
    drawHead(); drawFound(true); $('search').placeholder = hintText(); $('search').focus();
  }
  $('clear').innerHTML = glyph('bin'); $('name').insertAdjacentHTML('beforeend', glyph('pen')); $('ask').insertAdjacentHTML('afterbegin', glyph('find'));
  all('#sort label').forEach(l => l.querySelector('span').insertAdjacentHTML('afterbegin', glyph(l.dataset.g)));
  $('taskback').innerHTML = glyph('back');
  $('taskback').onclick = () => { const s = task && task.step !== undefined; task = null; stopRecording(); $('search').value = ''; if (s) sortBy('steps'); drawHead(); drawFound(true); };
  async function store(next, at, said, rules) {
    const before = keys, beforeRules = follow, was = sel, wasPage = page;
    rules = rules || follow;
    try { keysRev = (await api('PUT', '/keys', { keys: next, follow: bare(rules) })).rev; }
    catch (e) { page = Math.min(wasPage, pages() - 1); drawGrid(); drawHead(); toast(e.message); return false; }
    keys = next; follow = rules; rev = Date.now(); page = Math.min(page, pages() - 1);
    pick(at === undefined ? sel : at);
    if (said) toast(said, () => { page = was < TOP + SMALL ? Math.min(wasPage, (before.length - TOP - SMALL) / TOP) : (was - SMALL) / TOP | 0; store(before, was, '', beforeRules); });
    return true;
  }
  const putKey = (k, said) => store(keys.map((o, i) => i === sel ? k : o), sel, said);
  // choose gives the key, or the step that is being chosen, something to do.
  function choose(kind, target, label) {
    if (!task) return putKey({ kind, target, label: label.slice(0, 24) }, keys[sel].kind ? 'Key changed' : 'Key added');
    const list = stepsOf(keys[sel]); list[task.step] = { kind, target, label: label.slice(0, 24) };
    return putSteps(list, task.step < stepsOf(keys[sel]).length ? 'Step changed' : 'Step added');
  }
  // A key with one step is an ordinary key again. With more, it keeps its name.
  function putSteps(list, said) {
    const k = keys[sel];
    if (!list.length) return putKey({ ...EMPTY }, said);
    if (list.length === 1 && list[0].kind !== 'wait') return putKey({ ...list[0], label: k.kind === 'steps' && k.label ? k.label : list[0].label || nameOf(list[0]) }, said).then(() => { sortBy('steps'); drawFound(true); });
    return putKey({ kind: 'steps', target: JSON.stringify(list), label: k.label || nameOf(list[0]) }, said);
  }
  const nameOf = s => s.kind === 'text' ? oneLine(s.target).slice(0, 24) : s.label || 'Steps';

  $('label').onkeydown = e => { if (e.key === 'Enter') $('label').blur(); if (e.key === 'Escape') { $('label').value = keys[sel].label; $('label').blur(); } };
  $('label').onchange = () => {
    const name = $('label').value.trim();
    if (!name || name === keys[sel].label) { $('label').value = keys[sel].label; return; }
    store(keys.map((k, i) => i === sel ? { ...k, label: name } : k), sel, 'Name changed');
  };
  $('clear').onclick = () => store(keys.map((k, i) => i === sel ? { ...EMPTY } : k), sel, 'Key removed');

  // ---- what a key can do ----
  const PROPER = { youtube: 'YouTube', github: 'GitHub', whatsapp: 'WhatsApp', linkedin: 'LinkedIn', chatgpt: 'ChatGPT', tiktok: 'TikTok', imdb: 'IMDb', bbc: 'BBC', cnn: 'CNN', ebay: 'eBay' };
  function siteName(url) {
    const parts = url.replace(/^https?:\/\//i, '').split(/[\/?#:]/)[0].toLowerCase().split('.');
    while (parts.length > 2 && ['www', 'web', 'app', 'm', 'en', 'my'].includes(parts[0])) parts.shift();
    const n = /^\d+$/.test(parts[0]) ? parts.join('.') : parts[0];
    return PROPER[n] || n.charAt(0).toUpperCase() + n.slice(1);
  }
  // meant recognises a link, a file or folder, or a shortcut in what was typed or pasted.
  function meant(q) {
    q = q.replace(/^"(.*)"$/, '$1').trim();
    if (/^https?:\/\/\S+$/i.test(q)) return { kind: 'open', target: q, label: siteName(q), say: 'Open ' + q.replace(/^https?:\/\/(www\.)?/i, ''), icon: 'web' };
    if (/^[a-z]:[\\/]|^\\\\|^%\w+%|^(shell|ms-[a-z-]+):|^[^\s\\/]+\.(exe|lnk|msc|cpl|bat|cmd)$/i.test(q)) return { kind: 'open', target: q, label: (q.replace(/[\\/]+$/, '').split(/[\\/:]/).pop() || q).replace(/\.\w{2,4}$/, ''), say: 'Open ' + q, icon: 'app' };
    if (/^(localhost|\d+\.\d+\.\d+\.\d+)(:\d+)?(\/\S*)?$/i.test(q)) return { kind: 'open', target: 'http://' + q, label: siteName(q), say: 'Open ' + q, icon: 'web' };
    if (/^[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}(:\d+)?([\/?#]\S*)?$/i.test(q)) return { kind: 'open', target: 'https://' + q, label: siteName(q), say: 'Open ' + q, icon: 'web' };
    if (/^((ctrl|control|alt|shift|win)\s*\+\s*)+\S+$|^f([1-9]|1\d|2[0-4])$/i.test(q)) return { kind: 'hotkey', target: q, label: q, say: 'Press ' + q, icon: 'hotkey' };
    return null;
  }
  // best puts names that begin with what was typed first, then those with a word that does.
  function best(list, low) {
    const rank = n => n.startsWith(low) ? 0 : n.split(/[^a-z0-9]+/).some(w => w.startsWith(low)) ? 1 : 2;
    return list.map(a => [a, a.name.toLowerCase()]).filter(([, n]) => n.includes(low)).sort((a, b) => rank(a[1]) - rank(b[1])).map(([a]) => a);
  }
  function sortBy(v) { all('[name=sort]').forEach(r => { r.checked = r.value === v; }); }
  all('[name=sort]').forEach(r => { r.onchange = () => { stopRecording(); $('search').value = ''; if (r.value === 'hotkey') startRecording(); drawFound(true); const f = { text: 'words', link: 'address', hotkey: 'record' }[r.value]; if (f) $(f).focus(); }; });
  const seconds = ms => ms === 500 ? 'Half a second' : ms / 1000 + (ms === 1000 ? ' second' : ' seconds');

  // ---- a text that is pasted ----
  $('words').oninput = () => { $('keep').disabled = !$('words').value.trim(); };
  $('keep').onclick = () => { const t = $('words').value; choose('text', t, oneLine(t).slice(0, 24)); };

  // ---- steps ----
  function sayStep(s) {
    if (s.kind === 'wait') return 'Wait ' + seconds(+s.target).toLowerCase();
    if (s.kind === 'hotkey') return 'Press ' + s.target;
    if (s.kind === 'text') return 'Paste “' + oneLine(s.target) + '”';
    if (s.kind === 'sound') return 'Play through ' + s.label;
    if (s.kind === 'action') return (actions.find(a => a.id === s.target) || { name: s.label }).name;
    return 'Open ' + s.label;
  }
  let moved = null;
  function drawSteps() {
    const list = stepsOf(keys[sel]);
    const move = (from, to) => { if (to < 0 || to >= list.length || from === to) return; const l = list.slice(); l.splice(to, 0, l.splice(from, 1)[0]); putSteps(l, 'Step moved').then(() => { const b = $('steps').children[to]; if (b) b.querySelector('.say').focus(); }); };
    $('steps').replaceChildren(...list.map((s, i) => {
      const pic = s.kind === 'app' || s.kind === 'open' ? make('img', { alt: '', draggable: false }) : make('i', { innerHTML: glyph(signOf(s)) });
      if (pic.tagName === 'IMG') { pic.onerror = () => pic.replaceWith(tile(s.label, isWeb(s.target) ? '' : 'app')); pic.src = '/icon?of=' + encodeURIComponent(s.target); }
      const say = make('button', { type: 'button', className: 'say', title: sayStep(s) + '. Click to change it, drag to move it.', onclick: () => begin({ step: i }) }, pic, make('span', { textContent: sayStep(s) }));
      say.onkeydown = e => { if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) { e.preventDefault(); move(i, i + (e.key === 'ArrowUp' ? -1 : 1)); } };
      const x = make('button', { type: 'button', className: 'side', innerHTML: glyph('x'), title: 'Remove this step', onclick: () => putSteps(list.filter((_, n) => n !== i), 'Step removed') });
      x.setAttribute('aria-label', `Remove step ${i + 1}`);
      const li = make('li', { draggable: true }, say, x);
      li.ondragstart = e => { moved = i; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', sayStep(s)); };
      li.ondragend = () => { moved = null; };
      li.ondragover = e => { if (moved === null) return; e.preventDefault(); li.classList.add(moved < i ? 'below' : 'above'); };
      li.ondragleave = () => li.classList.remove('above', 'below');
      li.ondrop = e => { e.preventDefault(); li.classList.remove('above', 'below'); const from = moved; moved = null; if (from !== null) move(from, i); };
      return li;
    }));
    $('addstep').disabled = list.length >= 12;
    $('stepsay').textContent = !list.length ? 'One tap can do several things, one after the other. Start with the first step.'
      : list.length === 1 ? 'Add another step, and the key does both.' : 'Keys and text wait until the app before them is open. Drag a step to move it.';
  }
  $('addstep').onclick = () => begin({ step: stepsOf(keys[sel]).length });

  // ---- what the panel offers ----
  const usable = () => task ? actions.filter(a => !a.group.tablet) : actions; // steps can't open something on the tablet
  // Keys that Windows or Perch takes for itself while a shortcut is being recorded, and other single ones.
  const SINGLE = [['Esc'], ['Tab'], ['Space'], ['Enter'], ['Backspace', 'Back'], ['Delete', 'Del'], ['Insert', 'Ins'], ['PrintScreen', 'Print'], ['Home'], ['End'], ['PageUp', 'Page up'], ['PageDown', 'Page down'], ['Left', '←'], ['Up', '↑'], ['Down', '↓'], ['Right', '→']];
  const caps = keysText => make('span', { className: 'caps' }, ...keysText.split(/\+(?=.)/).map(t => make('kbd', { textContent: t })));
  const sign = g => make('i', { innerHTML: glyph(g) });
  const shot = (src, name) => { const im = make('img', { alt: '', loading: 'lazy', draggable: false, src }); im.onerror = () => im.replaceWith(tile(name)); return im; };
  const title = (t, more) => make('h3', { textContent: t }, ...(more ? [make('small', { textContent: more })] : []));
  const note = t => make('p', { className: 'note', textContent: t });
  const part = (kind, items) => make('div', { className: kind }, ...items);
  // one thing to choose: a picture with its name below it, or beside it in a list
  function item(pic, name, on, run, more) {
    const b = make('button', { type: 'button', title: name, onclick: run }, make('span', { className: 'pic' }, pic), make('span', { className: 'name', textContent: name }));
    b.setAttribute('aria-pressed', !!on);
    if (more) b.append(more);
    return b;
  }
  let nowOpen = [], openAt = 0;
  async function readOpen() { // apps with a window, for a few seconds at a time
    if (Date.now() - openAt > 4000) { try { nowOpen = await api('GET', '/fronts') || []; } catch (e) { nowOpen = []; } openAt = Date.now(); }
    return nowOpen;
  }

  let drawing = 0;
  async function drawFound(fresh) {
    const list = $('found'), q = $('search').value.trim(), low = q.toLowerCase(), k = keys[sel], turn = ++drawing;
    if (!k) return;
    if (!apps) {
      list.replaceChildren(note('Reading your Start menu…'));
      try { apps = await api('GET', '/apps') || []; } catch (e) { list.replaceChildren(note(e.message)); return; }
      if (turn !== drawing) return;
    }
    const fronts = !!task && task.page !== undefined;
    let what = document.querySelector('[name=sort]:checked').value; const parts = [];
    if (what === (task ? 'steps' : 'wait')) { sortBy('app'); what = 'app'; }
    const on = w => !q && !fronts && what === w, now = present();
    const writing = on('text'), chain = on('steps');
    $('sort').hidden = fronts;
    $('write').hidden = !writing; $('chain').hidden = !chain; $('shelf').hidden = writing || chain; $('ask').hidden = !q && !fronts && what !== 'app' && what !== 'action';
    $('site').hidden = !on('link'); $('record').hidden = !on('hotkey');
    if (writing) {
      if (fresh) { $('words').value = now.kind === 'text' ? now.target : ''; $('keep').disabled = !$('words').value; }
      $('keep').textContent = now.kind === 'text' ? 'Save text' : task ? 'Use this text' : k.kind ? 'Use this text' : 'Add key';
      return;
    }
    if (chain) { drawSteps(); return; }
    const appItem = a => {
      const at = keys.findIndex(o => opens(o, a)), used = !task && at >= 0 && at !== sel;
      const b = item(shot('/icon?id=' + encodeURIComponent(a.id), a.name), a.name, opens(now, a), () => choose('app', a.id, a.name));
      if (used) { b.classList.add('used'); b.title += at >= TOP && at < TOP + SMALL ? ', already on a small key' : `, already on page ${at < TOP ? 1 : ((at - SMALL) / TOP | 0) + 1}`; b.firstChild.append(sign('tick')); }
      return b;
    };
    const outItem = o => item(sign(o.kind), o.name + (outputs.some(p => p !== o && p.name === o.name) ? ` (${o.of})` : ''), now.kind === 'sound' && now.target === o.id, () => choose('sound', o.id, o.name));
    const actItem = (a, of) => { const b = item(sign(a.id), a.name, now.kind === 'action' && now.target === a.id, () => choose('action', a.id, a.name), of === true ? make('span', { className: 'of', textContent: a.group.name }) : ''); b.dataset.l = a.group.name; return b; };
    let rail = null;
    if (fronts) {
      const open1 = await readOpen(); if (turn !== drawing) return;
      const mine = q ? best(open1, low) : open1, rest = (q ? best(apps, low) : apps).filter(a => !open1.some(f => f.name === a.name));
      if (mine.length) parts.push(title('Open now'), part(q ? 'rows' : 'tiles', mine.map(f => item(face(f), f.name, false, () => open(f)))));
      if (rest.length) parts.push(title('All apps'), part(q ? 'rows' : 'tiles all', rest.map(a => item(shot('/icon?id=' + encodeURIComponent(a.id), a.name), a.name, false, async () => { try { open(await api('POST', '/front', { id: a.id })); } catch (e) { toast(e.message); } }))));
      if (!parts.length) parts.push(note('No app with that name.'));
      if (!q) rail = letters;
    } else if (q) {
      const m = meant(q), A = best(apps, low), can = usable(), P = best(can, low).concat(can.filter(a => a.group.name.toLowerCase().includes(low) && !a.name.toLowerCase().includes(low))), O = best(outputs, low);
      if (m) parts.push(part('rows', [item(sign(m.icon), m.say, false, () => choose(m.kind, m.target, m.label))]));
      if (A.length) parts.push(title('Apps'), part('rows', A.map(appItem)));
      if (P.length) parts.push(title('Actions'), part('rows', P.map(a => actItem(a, true))));
      if (O.length) parts.push(title('Play through'), part('rows', O.map(outItem)));
      if (!parts.length) parts.push(note('Nothing with that name. You can also paste a link, or the path of a folder or program.'));
    } else if (what === 'app') {
      const names = (await readOpen()).map(f => f.name.toLowerCase()); if (turn !== drawing) return;
      const mine = apps.filter(a => names.includes(a.name.toLowerCase())).slice(0, 8);
      if (mine.length) parts.push(title('Open now'), part('tiles', mine.map(appItem)), title('All apps'));
      parts.push(apps.length ? part('tiles all', apps.map(appItem)) : note('No apps found. Paste the path of a program in the search instead.'));
      rail = letters;
    } else if (what === 'link') {
      if (fresh) fillSite(now);
      parts.push(title('Or a folder'), part('tiles short', folders.map(({ label: n, target: t }) => item(shot('/icon?of=' + encodeURIComponent(t), n), n, now.kind === 'open' && now.target.toLowerCase() === t.toLowerCase(), () => choose('open', t, n)))));
    } else if (what === 'hotkey') {
      drawRecord(now);
parts.push(title('Single keys'), part('caps4', SINGLE.map(([t, n]) => { const b = make('button', { type: 'button', textContent: n || t, title: t, onclick: () => choose('hotkey', t, (n || t).length > 1 ? n || t : t) }); b.setAttribute('aria-pressed', now.kind === 'hotkey' && now.target === t); return b; })));
    } else if (what === 'wait') parts.push(part('rows', [500, 1000, 2000, 3000, 5000, 10000, 20000, 30000].map(ms => item(sign('timer'), seconds(ms), now.kind === 'wait' && +now.target === ms, () => choose('wait', String(ms), '')))));
    else {
      try { outputs = (await api('GET', '/sound')).outputs; } catch (e) { outputs = []; } if (turn !== drawing) return;
      for (const g of groups.filter(g => !(g.tablet && task))) {
        const its = actions.filter(a => a.group === g).map(actItem);
        if (g.list.some(a => a.id === 'output') && outputs.length > 1) its.push(...outputs.map(o => { const b = outItem(o); b.dataset.l = g.name; return b; }));
        parts.push(title(g.name, g.inFront ? 'while it is in front' : ''), part('tiles short', its));
      }
      rail = () => groups.filter(g => !(g.tablet && task)).map(g => ({ of: g.name, node: make('span', { innerHTML: glyph(g.sign), title: g.name }) }));
    }
    list.classList.toggle('asked', !!q);
    const at = list.scrollTop; list.replaceChildren(...parts);
    drawRail(rail);
    const chosen = list.querySelector('[aria-pressed=true]');
    list.scrollTop = !fresh ? at : chosen && !q ? list.scrollTop + chosen.getBoundingClientRect().top - list.getBoundingClientRect().top - 90 : 0;
    nowRail();
  }

  // ---- the letters beside the apps, or the groups beside the actions ----
  const letterOf = n => { const c = n.trim().normalize('NFD').charAt(0).toUpperCase(); return c >= 'A' && c <= 'Z' ? c : '#'; };
  const railed = () => [...$('found').querySelectorAll('[data-l]')];
  function letters() {
    const all = [...$('found').querySelectorAll('.all button')].map(b => b.dataset.l = letterOf(b.title));
    return [...new Set(all)].sort((a, b) => (a !== '#') - (b !== '#') || (a < b ? -1 : 1)).map(l => ({ of: l, node: make('span', { textContent: l }) }));
  }
  function drawRail(make1) {
    const list = make1 ? make1() : [], on = list.length >= 8;
    $('az').hidden = !on;
    $('az').replaceChildren(...list.map(r => { r.node.dataset.of = r.of; return r.node; }));
    $('az').classList.toggle('signs', !!list.length && !!list[0].node.firstElementChild);
    $('found').classList.toggle('lettered', on);
  }
  function nowRail() { // where the top of the list is
    if ($('az').hidden || aiming) return;
    const box = $('found').getBoundingClientRect(), its = railed(), end = $('found').scrollTop + $('found').clientHeight >= $('found').scrollHeight - 4;
    const b = end && $('found').scrollTop ? its[its.length - 1] : its.find(b => b.getBoundingClientRect().bottom > box.top + 45);
    [...$('az').children].forEach(s => s.classList.toggle('on', !!b && s.dataset.of === b.dataset.l));
  }
  let aiming = false, scrolled = 0;
  $('found').onscroll = () => { cancelAnimationFrame(scrolled); scrolled = requestAnimationFrame(nowRail); };
  function aim(e) {
    const kids = [...$('az').children], s = kids.find(s => e.clientY < s.getBoundingClientRect().bottom) || kids[kids.length - 1];
    if (!s) return;
    const its = railed(), b = its.find(b => b.dataset.l === s.dataset.of), box = $('found');
    kids.forEach(o => o.classList.toggle('on', o === s));
    its.forEach(o => o.classList.toggle('far', o.dataset.l !== s.dataset.of));
    if (b) box.scrollTop += b.getBoundingClientRect().top - box.getBoundingClientRect().top - ($('az').classList.contains('signs') ? 46 : 12);
  }
  $('az').onpointerdown = e => { e.preventDefault(); aiming = true; $('az').setPointerCapture(e.pointerId); aim(e); };
  $('az').onpointermove = e => { if (aiming) aim(e); };
  $('az').onpointerup = $('az').onpointercancel = () => { aiming = false; setTimeout(() => { if (!aiming) railed().forEach(b => b.classList.remove('far')); }, 700); };

  // Arrow keys walk through what is offered.
  $('found').onkeydown = e => {
    const d = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 2, ArrowUp: -2 }[e.key], its = [...$('found').querySelectorAll('button')], i = its.indexOf(document.activeElement);
    if (!d || i < 0) return;
    e.preventDefault();
    let to = its[i + d];
    if (d === 2 || d === -2) { // the nearest one on the next line
      const me = its[i].getBoundingClientRect(), far = (d === 2 ? its.slice(i + 1) : its.slice(0, i).reverse()).map(b => [b, b.getBoundingClientRect()]).filter(([, r]) => d === 2 ? r.top > me.top + 4 : r.top < me.top - 4);
      const line = far.filter(([, r]) => Math.abs(r.top - far[0][1].top) < 4);
      to = far.length ? line.sort((a, b) => Math.abs(a[1].left - me.left) - Math.abs(b[1].left - me.left))[0][0] : null;
      if (!to && d === -2) to = $('search');
    }
    if (to) to.focus();
  };
  $('search').oninput = () => drawFound(true);
  $('search').onkeydown = e => {
    if (e.key === 'Enter') { e.preventDefault(); const b = $('found').querySelector('button'); if (b && $('search').value.trim()) b.click(); }
    if (e.key === 'Escape') { $('search').value = ''; drawFound(true); }
    if (e.key === 'ArrowDown') { const b = $('found').querySelector('button'); if (b) { e.preventDefault(); b.focus(); } }
  };

  const present = () => task && task.step !== undefined ? stepsOf(keys[sel])[task.step] || EMPTY : keys[sel]; // the key or step that is being changed

  // ---- a website, with a name of its own ----
  let ownName = false; // someone typed a name, so a new address leaves it alone
  const goesTo = () => { const m = meant($('address').value); return m && m.kind === 'open' ? m : null; };
  function fillSite(now) {
    const mine = now.kind === 'open' && sortOf(now) === 'link' && !folderName(now.target);
    ownName = false;
    $('address').value = mine ? now.target.replace(/^https:\/\//i, '') : ''; $('called').value = mine ? now.label : '';
    saySite();
  }
  function saySite() {
    const m = goesTo(), now = present(), same = !!m && now.kind === 'open' && now.target === m.target, name = $('called').value.trim();
    $('called').placeholder = m ? m.label.slice(0, 24) : 'Name on the key';
    $('visit').disabled = !m || same && (!name || name === now.label);
    $('sitesay').textContent = !$('address').value.trim() || m ? 'Leave the name empty to use the site’s own. The path of a file, folder or program works too.' : 'Type an address like youtube.com, or paste a path like C:\\Photos.';
    $('visit').textContent = same ? 'Save' : now.kind ? 'Use' : 'Add';
  }
  all('#site label').forEach(l => l.insertAdjacentHTML('afterbegin', glyph(l.dataset.g)));
  $('address').oninput = () => {
    const m = goesTo(), now = present();
    if (!ownName) $('called').value = m && now.kind === 'open' && now.target === m.target ? now.label : '';
    saySite();
  };
  $('called').oninput = () => { ownName = !!$('called').value.trim(); saySite(); };
  $('site').onsubmit = e => { e.preventDefault(); const m = goesTo(); if (m && !$('visit').disabled) choose('open', m.target, $('called').value.trim() || m.label); };

  // ---- a shortcut ----
  function drawRecord(now) {
    const has = now.kind === 'hotkey' && !recording;
    $('record').replaceChildren(has ? caps(now.target) : make('b', { textContent: recording ? 'Press the keys now' : 'Record a shortcut' }),
      make('small', { textContent: recording ? 'They go to the program in front. Esc stops.' : has ? 'Click to press other keys' : 'Click, then press the keys together' }));
  }
  function startRecording() { recording = true; $('record').setAttribute('aria-pressed', true); }
  function stopRecording() { recording = false; $('record').setAttribute('aria-pressed', false); $('search').placeholder = hintText(); }
  $('record').onclick = () => { if (recording) stopRecording(); else startRecording(); drawFound(); $('record').focus(); };
  $('record').onkeydown = e => {
    if (!recording) return;
    const k = pressed(e, true); e.preventDefault();
    if (e.key === 'Escape') { stopRecording(); drawFound(); } else if (k) { stopRecording(); choose('hotkey', k, k); }
  };
  $('record').onkeyup = e => { if (e.key === ' ' || e.key === 'Enter') e.preventDefault(); }; // a recorded Space must not press the button as well
  $('record').onblur = () => { if (recording) { stopRecording(); drawRecord(present()); } }; // the list stays as it is, because a click may be on its way to it
  function hintText() { return task && task.page !== undefined ? 'Search your apps' : 'Search, or paste a link'; }
  // pressed turns a key press into text like Ctrl+Shift+M. Plain letters return '', so typing still works.
  function pressed(e, bareToo) {
    if (!(e.ctrlKey || e.altKey || e.metaKey || /^F\d+$/.test(e.key) || bareToo && /^(Enter|Tab|Backspace|Delete|Insert|Home|End|Page(Up|Down)|Arrow\w+| )$/.test(e.key))) return '';
    e.preventDefault();
    if (['Control', 'Shift', 'Alt', 'Meta'].includes(e.key)) return '';
    const named = { ' ': 'Space', ArrowLeft: 'Left', ArrowRight: 'Right', ArrowUp: 'Up', ArrowDown: 'Down' };
    const base = /^(Key|Digit)(.)$/.exec(e.code), k = base ? base[2] : named[e.key] || e.key;
    return [e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', e.metaKey && 'Win', k].filter(Boolean).join('+');
  }

  // ---- screens ----
  let sliding = 0, lightSig = '';
  function showLights(list) {
    if (Date.now() < sliding) return;
    const sig = JSON.stringify(list.map(l => [l.id, l.name, l.how]));
    if (sig !== lightSig) {
      lightSig = sig;
      $('lights').replaceChildren(...list.map(l => {
        const n = make('span', { textContent: l.name, title: l.name }), v = make('b'), r = make('input', { type: 'range', min: { dim: 10, tablet: 5 }[l.how] || 0, max: 100 });
        r.oninput = () => {
          sliding = Date.now() + 3000; v.textContent = r.value + '%'; paint(r);
          clearTimeout(r.wait); r.wait = setTimeout(() => api('POST', '/brightness', { levels: { [l.id]: +r.value } }).catch(e => toast(e.message)), 60);
        };
        return make('label', {}, n, r, v);
      }));
      const dim = list.filter(l => l.how === 'dim').map(l => l.name);
      $('lightnote').hidden = !dim.length;
      $('lightnote').textContent = dim.length ? `${dim.join(' and ')} didn’t take a brightness change over the cable, so Perch darkens the picture instead. For the real backlight, turn on DDC/CI in the monitor’s own menu and start Perch again.` : '';
    }
    list.forEach((l, i) => { const la = $('lights').children[i], r = la.querySelector('input'); r.value = l.level; paint(r); la.querySelector('b').textContent = l.level + '%'; });
  }
  function paint(r) { r.style.setProperty('--at', (r.value - r.min) / (r.max - r.min) * 100 + '%'); }
  all('[name=mode], [name=color]').forEach(r => r.onchange = async () => {
    const of = n => document.querySelector(`[name=${n}]:checked`).value;
    try { Theme.set(await api('POST', '/look', { mode: of('mode'), color: of('color') })); } catch (e) { toast(e.message); }
    refresh();
  });

  // ---- island ----
  function showIsle(s) {
    $('isleMedia').checked = !s.island.noMedia; $('isleNotes').checked = !s.island.noNotes; $('isleText').checked = !s.island.noText;
    $('isleText').disabled = !!s.island.noNotes;
    const bad = !s.island.noNotes && s.notes === 'denied' ? 'Windows doesn’t share them. In Windows Settings, open Privacy & security, then Notifications, and turn on “Let apps access your notifications”.'
      : !s.island.noNotes && /^(missing|failed)/.test(s.notes) ? 'Windows couldn’t hand them over. Perch’s log says why.' : '';
    $('islesay').textContent = bad || 'From all apps on this PC'; $('islesay').classList.toggle('bad', !!bad);
  }
  all('#island .switch').forEach(c => c.onchange = async () => {
    try { await api('POST', '/island', { noMedia: !$('isleMedia').checked, noNotes: !$('isleNotes').checked, noText: !$('isleText').checked }); } catch (e) { toast(e.message); }
    refresh();
  });
  $('isletest').onclick = async () => {
    $('isletest').disabled = true;
    try { await api('POST', '/notify', {}); $('isletold').textContent = 'Sent. If nothing appears on the PC either, Windows may be set to “Do not disturb”.'; } catch (e) { $('isletold').textContent = e.message; }
    setTimeout(() => { $('isletest').disabled = false; }, 1500);
  };

  // ---- drawing ----
  let dlist = [];
  const HELP = $('dsay').textContent;
  function drawKeys(list) {
    dlist = list;
    $('dkeys').replaceChildren(...list.map((k, i) => {
      const n = make('input', { value: k.label, maxLength: 14, spellcheck: false, onchange: saveDrawing }), v = make('input', { value: k.keys, placeholder: 'No keys', spellcheck: false, onchange: saveDrawing });
      n.setAttribute('aria-label', `Name of drawing key ${i + 1}`); v.setAttribute('aria-label', `Keys for drawing key ${i + 1}`);
      v.onkeydown = e => { const t = pressed(e); if (t) { v.value = t; saveDrawing(); } };
      return make('div', {}, n, v);
    }));
  }
  function drawSay(t) { $('dsay').textContent = t || HELP; $('dsay').classList.toggle('bad', !!t); }
  async function putDrawing(list, said) {
    const before = dlist;
    try { const d = await api('PUT', '/draw/keys', list); drawSay(''); if (said) { drawKeys(d.keys); toast(said, () => putDrawing(before, 'Your own keys are back')); } else { dlist = d.keys; } }
    catch (e) { drawSay(e.message); }
  }
  function saveDrawing() { putDrawing([...$('dkeys').children].map(d => ({ label: d.children[0].value, keys: d.children[1].value }))); }
  $('dreset').onclick = () => putDrawing([], 'The original keys are back');

  const pp = $('penpad'), pc = pp.getContext('2d');
  let at = null, tried = null;
  function padSize() { const r = devicePixelRatio; if (!pp.clientWidth || pp.width === Math.round(pp.clientWidth * r)) return; pp.width = Math.round(pp.clientWidth * r); pp.height = Math.round(pp.clientHeight * r); pc.scale(r, r); pc.lineCap = 'round'; pc.strokeStyle = '#0A2530'; }
  addEventListener('resize', padSize);
  function padPoint(e) {
    const pen = e.pointerType === 'pen', p = pen ? e.pressure : .3;
    pc.lineWidth = 1 + 11 * p; pc.beginPath(); pc.moveTo(at[0], at[1]); at = [e.offsetX, e.offsetY]; pc.lineTo(at[0], at[1]); pc.stroke();
    tried.n++; tried.low = Math.min(tried.low, p); tried.high = Math.max(tried.high, p);
    $('pensays').textContent = pen ? `Windows sees a pen. Line thickness ${Math.round(p * 100)}%.` : 'This is the mouse. Draw here from the tablet to test the pen.';
  }
  pp.onpointerdown = e => { pp.setPointerCapture(e.pointerId); at = [e.offsetX, e.offsetY]; tried = { type: e.pointerType, n: 0, low: 1, high: 0 }; padPoint(e); };
  pp.onpointermove = e => { if (at) for (const c of (e.getCoalescedEvents && e.getCoalescedEvents().length ? e.getCoalescedEvents() : [e])) padPoint(c); };
  pp.onpointerup = pp.onpointercancel = () => { if (at && tried.type === 'pen') api('POST', '/draw/tried', tried).catch(() => {}); at = null; };

  // ---- the tablet ----
  let tabError = '', lastTab = '', working = false;
  const button = (t, main, run) => make('button', { type: 'button', textContent: t, className: main ? 'main' : '', onclick: run });
  async function use(serial) {
    working = true; tabError = '';
    showTablet({ busy: 'Setting up the tablet', devices: [] });
    try { await api('POST', '/tablet', { serial }); } catch (e) { tabError = e.message; }
    working = false; refresh();
  }
  function showTablet(l, watching, battery, tools) {
    let title, body = '', steps = null, buttons = [], terms = false;
    const name = d => (d.model || 'Android device');
    const chosen = l.devices.find(d => d.serial === l.chosen), on = !!(chosen && l.ready);
    const blocked = l.devices.filter(d => d.state === 'unauthorized'), free = l.devices.filter(d => d.state === 'device' && d.serial !== l.chosen);
    if (l.busy) { title = l.busy; body = 'This takes a few seconds. If the tablet shows a message, accept it.'; }
    else if (l.adb === false) {
      title = tools && tools.busy ? 'Installing Google’s USB tool' : 'One free tool from Google is missing';
      if (tools && tools.busy) body = 'Windows gets it from Google. This takes about a minute.';
      else if (tools && tools.can && !tools.error) { body = 'Perch reaches the tablet with it. When you install it, you accept Google’s terms.'; terms = true; buttons = [button('Install it', true, () => act('/tools'))]; }
      else { if (tools && tools.can) buttons = [button('Try again', true, () => act('/tools'))]; steps = ['Press the Windows key, type “terminal” and open it.', 'Paste this and press Enter:  winget install Google.PlatformTools', 'Come back here. Perch finds it by itself.']; }
    } else if (on) {
      title = name(chosen);
      body = (watching ? 'Connected' : 'Connected, but the deck isn’t on its screen') + (battery ? `. Battery ${battery.level}%, ${battery.state}.` : '');
      if (!watching) buttons = [button('Show the deck', true, () => act('/tablet/open'))];
    } else if (blocked.length) {
      title = `Allow this PC on ${name(blocked[0]) === 'Android device' ? 'the tablet' : name(blocked[0])}`;
      body = 'The tablet asks “Allow USB debugging?”. Tick “Always allow from this computer”, then tap Allow. If you don’t see it, unlock the tablet and plug the cable in again.';
    } else if (free.length) {
      title = 'Which one is your deck?';
      body = 'Perch installs its small app there once and makes it the start screen. After that, everything updates over the cable.';
    } else {
      title = l.chosen ? 'Your tablet isn’t connected' : 'Connect your tablet';
      steps = l.chosen ? ['Plug the USB cable into the tablet and the PC, and unlock the tablet.', 'If nothing changes, check that USB debugging is still on.']
        : ['On the tablet, open Settings, then About tablet, and tap Build number seven times.', 'Go to System, then Developer options, and turn on USB debugging.', 'Plug the tablet into the PC with a data cable.'];
    }
    if (!l.busy) free.forEach(d => buttons.push(button(`Use ${name(d)}`, !on, () => use(d.serial))));
    const err = tabError || l.error || (l.adb === false && tools && tools.error), sig = JSON.stringify([title, body, steps, free, err, buttons.length]);
    $('tab').dataset.state = l.busy ? '' : on ? 'on' : 'off';
    $('tabname').textContent = l.busy ? 'Working…' : on ? 'Tablet connected' : 'No tablet';
    $('tabmore').textContent = on && battery ? `Battery ${battery.level}%` : '';
    if (sig === lastTab) return;
    lastTab = sig;
    $('tabTitle').textContent = title;
    $('tabText').textContent = err ? err + (body ? ' ' + body : '') : body;
    if (terms && !err) $('tabText').append(' ', make('a', { href: 'https://developer.android.com/studio/terms', target: '_blank', rel: 'noopener', textContent: 'Read them' }));
    $('tabText').classList.toggle('bad', !!err);
    $('tabSteps').hidden = !steps;
    $('tabSteps').replaceChildren(...(steps || []).map(t => make('li', { textContent: t })));
    $('tabButtons').replaceChildren(...buttons);
  }
  async function act(path, body) {
    tabError = '';
    try { return await api('POST', path, body || {}); }
    catch (e) { tabError = e.message; return null; }
    finally { refresh(); }
  }
  function showCare(s) {
    $('care').hidden = !s.link.ready;
    if ($('lighten').disabled) return;
    $('lighten').textContent = s.turnedOff ? 'Put the apps back' : 'Make it faster';
    $('lighten').dataset.on = s.turnedOff ? '1' : '';
    $('lightenText').textContent = s.turnedOff ? `${s.turnedOff} apps the deck doesn’t need are off. Nothing was deleted.` : 'Turns off apps a deck doesn’t need, like YouTube and Maps';
  }
  $('lighten').onclick = async () => {
    const back = $('lighten').dataset.on;
    $('lighten').disabled = true;
    $('lightenText').textContent = back ? 'Putting the apps back…' : 'Turning apps off. This can take a minute…';
    const r = await act(back ? '/tablet/restore' : '/tablet/lighten');
    $('lighten').disabled = false;
    if (r && !back) toast(r.names && r.names.length ? `${r.names.length} apps are off now` : 'There was nothing to turn off');
    refresh();
  };
  $('tabSettings').onclick = () => act('/tablet/settings');
  $('forget').onclick = () => { if (confirm('Stop using this tablet? Perch puts its apps, start screen and animations back, and removes the deck from it.')) act('/tablet/forget'); };

  // ---- this PC ----
  $('autostart').onchange = async () => {
    const want = $('autostart').checked;
    try { await api('POST', '/autostart', { on: want }); } catch (e) { $('autostart').checked = !want; toast(e.message); }
  };
  let locking = '';
  function showLock(s) {
    if (locking) { $('locktext').textContent = locking; return; }
    $('lockscreen').checked = s.lockScreen !== '';
    $('lockscreen').disabled = !s.lockScreen && !s.link.chosen;
    $('locktext').textContent = s.lockScreen === 'running' ? 'Shows before you sign in and whenever the PC is locked. Your PIN goes straight to Windows and is never saved.'
      : s.lockScreen ? 'It has stopped. Turn this off and on again.'
      : s.link.chosen ? 'With a keypad to unlock Windows. Windows asks for permission once.' : 'Connect the tablet first.';
  }
  async function setLock(on) {
    locking = 'Windows is asking for permission. Choose Yes in its window. If you don’t see it, look for a flashing shield in the taskbar.';
    $('lockscreen').disabled = true; if (last) { showNotice(last); showLock(last); }
    let bad = '';
    try { await api('POST', '/lockscreen', { on }); } catch (e) { bad = e.message; }
    locking = ''; $('lockscreen').disabled = false;
    toast(bad || (on ? 'The lock screen is ready' : 'The lock screen is off'));
    refresh();
  }
  $('lockscreen').onchange = () => setLock($('lockscreen').checked);

  $('shakes').onchange = async () => { try { await api('POST', '/shakes', { level: +$('shakes').value }); } catch (e) { toast(e.message); } $('shakes').blur(); refresh(); };
  $('clips').onchange = async () => { try { await api('POST', '/clips', { on: $('clips').checked }); } catch (e) { toast(e.message); } $('clips').blur(); refresh(); };

  // ---- new versions and reports ----
  let found1 = false; // a newer one is out, so the button goes to it
  $('look').onclick = async () => {
    if (found1) { try { await api('POST', '/page/newest', {}); $('newsay').textContent = 'Download “Update Perch.exe” there and open it. Your keys and settings stay.'; } catch (e) { toast(e.message); } return; }
    $('look').disabled = true; $('newsay').textContent = 'Asking GitHub…'; $('newsay').classList.remove('bad');
    try {
      const r = await api('POST', '/newest', {});
      found1 = r.newer;
      $('newsay').textContent = r.newer ? `Version ${r.version} is out` : 'You have the newest version';
      if (r.newer) { $('look').textContent = 'Get it'; $('look').className = 'main'; }
    } catch (e) { $('newsay').textContent = e.message; $('newsay').classList.add('bad'); }
    $('look').disabled = false;
  };
  async function copy(text) {
    try { await navigator.clipboard.writeText(text); return; } catch (e) { /* the older way */ }
    const t = make('textarea', { value: text }); document.body.append(t); t.select();
    const ok = document.execCommand('copy'); t.remove();
    if (!ok) throw new Error('The browser didn’t allow copying. Mark the text below and copy it.');
  }
  $('copyrep').onclick = async () => {
    try {
      const { text } = await api('GET', '/report');
      $('reptext').textContent = text; $('rep').hidden = false; $('sendrep').hidden = false;
      await copy(text);
      $('repsay').textContent = 'Copied. Look through it before you post it, because it can name your apps and websites.';
    } catch (e) { $('repsay').textContent = e.message; }
  };
  $('sendrep').onclick = () => api('POST', '/page/report', {}).catch(e => toast(e.message));

  // ---- copies ----
  async function bringBack(run, said) {
    try {
      const before = await api('GET', '/backup');
      await run(); fresh = true; page = 0; await refresh(); drawDays();
      toast(said, () => bringBack(() => api('POST', '/restore', before), 'Everything is as it was'));
    } catch (e) { toast(e.message); }
  }
  $('load').onclick = () => $('file').click();
  $('file').onchange = async () => {
    const f = $('file').files[0]; $('file').value = '';
    if (!f) return;
    let b; try { b = JSON.parse(await f.text()); } catch (e) { toast('This isn’t a copy that Perch has saved.'); return; }
    bringBack(() => api('POST', '/restore', b), 'Your copy is back');
  };
  async function drawDays() {
    let list = []; try { list = await api('GET', '/copies'); } catch (e) { return; }
    $('earlier').hidden = !list.length;
    $('days').replaceChildren(...list.map(d => make('option', { value: d, textContent: new Date(d + 'T12:00').toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' }) })));
  }
  $('goback').onclick = () => { const o = $('days').selectedOptions[0]; if (o) bringBack(() => api('POST', '/restore/' + o.value, {}), `Back to ${o.textContent}`); };
  drawDays();

  // ---- one thing that needs you ----
  let last = null, adding = false; // while Windows asks about the camera
  function showNotice(s) {
    const here = location.hash.slice(1) || 'keys';
    let text = '', name = '', run = null;
    if (locking) text = locking;
    else if (s.lockOld) { text = 'The tablet’s lock screen has an update. Windows asks for permission once.'; name = 'Update'; run = () => setLock(true); }
    else if (s.camOld && !adding) { text = 'The camera has an update. Windows asks for permission once.'; name = 'Update'; run = async () => { adding = true; showNotice(s); try { await camera({ on: true }); } finally { adding = false; refresh(); } }; }
    else if (!s.link.busy && !s.link.ready && here !== 'general') { text = s.link.chosen ? 'Your tablet isn’t connected. You can change everything here meanwhile.' : 'Connect your tablet to see the deck on it.'; name = 'Show how'; run = () => { location.hash = 'general'; }; }
    $('notice').hidden = !text; $('noticetext').textContent = text;
    $('noticego').hidden = !name; $('noticego').textContent = name; $('noticego').onclick = run;
  }

  // ---- the tablet's camera and microphone ----
  function showCamera(c) {
    if (!adding) $('cam').checked = c.on;
    $('camsay').textContent = adding ? 'Windows asks for your permission' : c.on && c.can ? c.can : c.who ? `${c.who} uses it now` : c.on ? 'Choose “Perch Camera” in your app' : 'Windows 11 asks for your permission once';
    $('camsay').classList.toggle('bad', !adding && c.on && !!c.can);
    all('[name=camside]').forEach(r => { r.checked = r.value === c.side; });
    if ($('campic').src && !$('campic').hidden) $('camtry').textContent = c.bad || 'This shows what the tablet sends. Nothing is recorded.';
    if (document.activeElement !== $('mic')) $('mic').checked = c.mic;
    $('micsay').textContent = !c.cable ? 'Windows can’t add a microphone by itself. It needs the program below.' : c.hears ? `${c.hears} uses it now` : c.mic ? `Choose “${c.cable}” as the microphone in your app` : `Works through “${c.cable}”`;
    $('mic').disabled = !c.cable; $('cable').hidden = !!c.cable;
    $('micmeter').hidden = !c.listens; $('loud').firstElementChild.style.transform = `scaleX(${Math.min(1, Math.sqrt(c.loud)).toFixed(3)})`;
  }
  async function camera(change) {
    try { showCamera(await api('POST', '/camera', change)); } catch (e) { toast(e.message); lookCamera(); }
  }
  async function lookCamera() { try { showCamera(await api('GET', '/camera')); } catch (e) { /* the notice at the top says it */ } }
  $('cam').onchange = async () => { adding = $('cam').checked; const on = adding; if (adding) $('camsay').textContent = 'Windows asks for your permission'; $('cam').disabled = true; try { await camera({ on }); } finally { adding = false; $('cam').disabled = false; lookCamera(); } };
  $('mic').onchange = () => { $('mic').blur(); camera({ mic: $('mic').checked }); };
  all('[name=camside]').forEach(r => { r.onchange = () => camera({ side: r.value }); });
  function peekCamera(on) {
    const p = $('campic');
    $('camlook').textContent = on ? 'Hide' : 'Show';
    p.hidden = !on;
    if (on) p.src = '/camera/live?' + Date.now(); else p.removeAttribute('src');
  }
  $('camlook').onclick = () => peekCamera($('campic').hidden);
  addEventListener('hashchange', () => { if (location.hash !== '#camera') peekCamera(false); else lookCamera(); });
  document.addEventListener('visibilitychange', () => { if (document.hidden) peekCamera(false); }); // no light in the tablet's camera for a window that nobody sees
  setInterval(() => { if (!document.hidden && location.hash === '#camera') lookCamera(); }, 700);
  if (location.hash === '#camera') lookCamera();

  let fresh = true, version = '';
  async function refresh() {
    let s;
    try { s = await api('GET', '/state'); }
    catch (e) { $('notice').hidden = false; $('noticetext').textContent = e.message; $('noticego').hidden = true; $('tab').dataset.state = 'off'; $('tabname').textContent = 'Perch is closed'; $('tabmore').textContent = ''; return; }
    if (version && s.version !== version) { location.reload(); return; }
    version = s.version; last = s;
    if (fresh) { fresh = false; keys = s.keys; follow = s.follow; keysRev = s.rev; groups = s.actions; actions = groups.flatMap(g => g.list.map(a => ({ ...a, group: g }))); folders = s.folders; $('autostart').checked = s.autostart; drawKeys(s.draw.keys); pick(0); api('GET', '/sound').then(r => { outputs = r.outputs; drawGrid(); drawHead(); }).catch(() => {}); }
    if (s.rev !== keysRev && s.keys) { // arranged on the tablet in the meantime
      const was = JSON.stringify(keys[sel]);
      keys = s.keys; follow = s.follow; keysRev = s.rev; rev = Date.now(); page = Math.min(page, pages() - 1); hush();
      if (!keys[sel]) sel = first(page);
      if (JSON.stringify(keys[sel]) !== was && document.activeElement !== $('search') && document.activeElement !== $('words')) pick(sel); else { drawGrid(); drawHead(); }
    }
    if (!working) showTablet(s.link, s.watching > 0, s.battery, s.tools);
    showCare(s); showLights(s.lights); showIsle(s); showLock(s); showNotice(s);
    Theme.set(s.look);
    all('[name=mode]').forEach(r => { r.checked = r.value === s.mode; });
    all('[name=color]').forEach(r => { r.checked = r.value === s.color; });
    $('ver').textContent = `Perch ${s.version}` + (s.customUI ? ', with the screen files from the “ui” folder' : '');
    if (document.activeElement !== $('clips')) $('clips').checked = s.clips;
    if (document.activeElement !== $('shakes')) $('shakes').value = s.shakes;
    const ks = JSON.stringify(s.kits);
    if (ks !== kitSig) { kitSig = ks; kits = s.kits; if (kit) kit = kits.find(k => k.id === kit.id && k.have && !k.own) || null; drawGrid(); }
    $('temp').textContent = s.cpuTemp ? 'Comes from LibreHardwareMonitor' : 'Windows doesn’t share it. It appears when LibreHardwareMonitor runs with its Remote Web Server on.';
  }
  show(); refresh();
  setInterval(() => { if (!document.hidden) refresh(); }, 2000);
})();
