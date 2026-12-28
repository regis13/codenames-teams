'use strict';
// ---------- helpers ----------
const $ = (id) => document.getElementById(id);
const store = {
  get(k) { try { return localStorage.getItem('cn-' + k); } catch { return null; } },
  set(k, v) { try { localStorage.setItem('cn-' + k, v); } catch { /* private mode */ } },
};
const LANG = TEXT[store.get('lang')] ? store.get('lang') : (() => {
  for (const l of navigator.languages || []) {
    const c = l.slice(0, 2).toLowerCase();
    if (c === 'uk') return 'uk';
    if (c === 'ru' || c === 'be') return 'ru';
  }
  return 'uk';
})();
document.documentElement.lang = LANG;
const t = (key, ...args) => (TEXT[LANG][key] ?? key).replace(/\{(\d)\}/g, (_, i) => args[i]);

// h('button.big', {onclick}, 'text', child…) makes an element. Text is never HTML.
function h(tag, props, ...children) {
  const [name, ...classes] = tag.split('.');
  const e = document.createElement(name);
  e.className = classes.join(' ');
  for (const [k, v] of Object.entries(props || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k.startsWith('on')) e[k] = (ev) => { v(ev); }; // no result: false would cancel the key or the click
    else if (k === 'class') e.className += ' ' + v;
    else if (k === 'value') e.value = v;
    else if (k === 'checked') e.checked = v;
    else if (k.startsWith('--')) e.style.setProperty(k, v);
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...children.flat(9).filter((c) => c !== null && c !== undefined && c !== false));
  return e;
}

// paint replaces the content of a part only when its key changed, so that fields keep the focus.
const painted = new Map();
let painting = false; // some browsers send blur when a field is replaced
function paint(id, key, make) {
  key = JSON.stringify(key);
  const box = $(id);
  if (!box || painted.get(box) === key) return;
  painted.set(box, key);
  const old = box.contains(document.activeElement) ? document.activeElement : null, at = old?.tagName === 'TEXTAREA' ? old.selectionStart : null;
  painting = true;
  box.replaceChildren(...[make()].flat(9).filter(Boolean));
  painting = false;
  const same = old?.id && $(old.id); // a person who types stays in the field
  if (same) {
    same.focus();
    if (at !== null) same.setSelectionRange(at, at);
    else if (same.type === 'number') { // the old number is selected; behind a number that is not complete there is the cursor
      const end = same.id.slice(4) in typed ? same.value.length : 0;
      same.type = 'text'; same.setSelectionRange(end, same.value.length); same.type = 'number';
    }
  }
}

let toastTimer;
function toast(text) {
  $('toast').textContent = text;
  $('toast').classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('toast').classList.remove('show'), 3500);
}

// ---------- sound ----------
let audio, muted = store.get('muted') === '1';
for (const ev of ['pointerdown', 'keydown']) document.addEventListener(ev, () => { audio ??= new (window.AudioContext || window.webkitAudioContext)(); audio.resume(); }, { passive: true });
function beep(...notes) {
  if (muted || !audio || audio.state !== 'running') return;
  notes.forEach(([freq, at, length = 0.12, volume = 0.14, type = 'sine']) => {
    const o = audio.createOscillator(), g = audio.createGain(), s = audio.currentTime + at;
    o.frequency.value = freq; o.type = type;
    g.gain.setValueAtTime(volume, s);
    g.gain.exponentialRampToValueAtTime(0.0001, s + length);
    o.connect(g).connect(audio.destination);
    o.start(s); o.stop(s + length);
  });
}

// ---------- state ----------
let S = null; // the last state of the server
let confirmed = null; // the settings that the server has
let received = 0; // performance.now() of this state
let sets = [], home = '', lib = 0;
async function readSets() { ({ sets, home, lib } = await (await fetch('/api/sets')).json()); }
const roomID = (location.pathname.match(/^\/r\/([a-z0-9]+)$/) || [])[1];
const me = () => S.players.find((p) => p.id === S.you);
const player = (id) => S.players.find((p) => p.id === id);
const isHost = () => S.you === S.host;
const running = () => S.game && !S.game.winner;
const DOTS = ['#f6c945', '#7ed957', '#c78bff', '#ff9f45', '#4de0d0', '#ff7ac0', '#a8b4ff', '#d8ff6b', '#ffb3a7', '#9adfff', '#e0c097', '#b0ffb8'];
const dot = (id) => h('i.dot', { '--c': DOTS[(parseInt(id.slice(1), 10) - 1) % DOTS.length], title: player(id)?.name });

// ---------- connection ----------
let ws = null, fails = 0, retry = null, stopped = false;
function connect() {
  clearTimeout(retry);
  if (stopped) return;
  const scheme = location.protocol === 'https:' ? 'wss://' : 'ws://';
  const socket = ws = new WebSocket(`${scheme}${location.host}/ws/${roomID}`);
  socket.onopen = () => socket.send(JSON.stringify({ type: 'hello', name: store.get('name') || '' }));
  socket.onmessage = (e) => {
    const m = JSON.parse(e.data);
    if (m.type === 'error') {
      if (S) { S.settings = confirmed; painted.delete($('setup')); lobby(); } // a refused setting goes back
      return toast(TEXT[LANG].err[m.error] || TEXT[LANG].err.action);
    }
    fails = 0;
    const old = S;
    S = m; confirmed = m.settings; received = performance.now();
    render(old);
    if (m.lib !== lib) { // the words changed on the server
      lib = m.lib;
      readSets().then(() => { painted.delete($('setup')); if (S) lobby(); }, () => { lib = -1; });
    }
  };
  socket.onclose = (e) => {
    if (socket !== ws) return;
    const final = { 4404: 'noRoom', 4403: 'kicked', 4429: 'roomFull' }[e.code];
    if (final) { stopped = true; return message(t(final), e.code !== 4404); }
    fails++;
    $('lost') || document.body.append(h('div.lost', { id: 'lost' }));
    $('lost').replaceChildren(t('lost'), ' ', fails > 4 ? h('button', { onclick: () => location.reload() }, t('reload')) : '');
    retry = setTimeout(connect, Math.min(400 * 2 ** fails, 5000));
  };
}
const wake = () => { if (!document.hidden && roomID && S && !stopped && ws?.readyState > 1) connect(); };
document.addEventListener('visibilitychange', wake);
window.addEventListener('online', wake);
window.addEventListener('pageshow', wake);
function send(type, more) {
  if (ws?.readyState === 1) ws.send(JSON.stringify({ type, ...more }));
  else toast(t('lost'));
}

// ---------- start page ----------
function setLang(l) { store.set('lang', l); location.reload(); }
const langs = () => h('span.langs', null, ['uk', 'ru'].map((l) => h('button.flat', { 'aria-pressed': String(l === LANG), onclick: () => setLang(l) }, l.toUpperCase())));
const nameField = () => h('input', { id: 'name', maxlength: 20, value: store.get('name') || '', placeholder: t('yourName'), 'aria-label': t('yourName'), autocomplete: 'nickname' });
function takeName() {
  const v = $('name').value.trim();
  if (!v) { $('name').focus(); return false; }
  store.set('name', v);
  return true;
}
function message(text, canReturn) { // the end of the room for this player
  S = null; $('flash').hidden = true;
  for (const d of document.querySelectorAll('dialog')) d.remove();
  $('top').replaceChildren(h('span.grow'), langs());
  $('lost')?.remove();
  document.body.classList.remove('in-room');
  $('main').replaceChildren(h('section.box', null, h('h1', null, text),
    canReturn ? h('button.big', { onclick: () => location.reload() }, t('again')) : '',
    h('button.big', { onclick: () => { location.href = '/'; } }, t('toStart'))));
}
function startPage() {
  $('top').replaceChildren(home ? h('a.flat', { href: home }, '← ' + t('allGames')) : '', h('span.grow'), rulesLink(t('rules')), langs());
  const create = async () => {
    if (!takeName()) return;
    const r = await fetch('/api/rooms', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: store.get('settings') || '{}' }).catch(() => null);
    if (r?.ok) location.href = '/r/' + (await r.json()).room;
    else toast(r?.status === 503 ? t('roomFull') : TEXT[LANG].err.action);
  };
  const enter = () => {
    const code = ($('code').value.trim().toLowerCase().match(/([a-z0-9]{6})\/?$/) || [])[1];
    if (code && takeName()) location.href = '/r/' + code;
  };
  $('main').replaceChildren(h('section.box', null, h('h1', null, t('title')), h('p', null, t('intro')),
    nameField(), h('button.big.go', { onclick: create }, t('create')),
    h('p.dim', null, t('haveCode')),
    h('div.row', null, h('input', { id: 'code', 'aria-label': t('haveCode'), autocapitalize: 'none', autocomplete: 'off', onkeydown: (e) => e.key === 'Enter' && enter() }), h('button', { onclick: enter }, t('join')))));
}
function rulesPage() {
  const r = RULES[LANG], sign = { own: 'red', other: 'blue', neutral: 'neutral', black: 'black' };
  document.title = 'Codenames: ' + r.title;
  // back to the room: its tab is usually still open, then only this one closes; if not, the room opens here
  const room = (location.search.match(/^\?room=([a-z0-9]+)$/) || [])[1], back = room ? '/r/' + room : '/';
  const close = (e) => {
    try { if (!opener || opener.closed || opener.location.pathname !== back) return; } catch { return; } // the tab shows another site now
    e.preventDefault();
    opener.focus();
    window.close();
  };
  $('top').replaceChildren(h('a.flat', { href: back, onclick: close }, '← ' + r.back), h('span.grow'), langs());
  const part = (x) => (x === 'cards' ? h('ul.results', null, r.cards.map(([k, name, text]) => h('li', null, h('span.chip', { class: sign[k] }, SIGN[sign[k]]), h('div', null, h('b', null, name), h('div', null, text)))))
    : Array.isArray(x) ? h('ul', null, x.map((y) => h('li', null, y))) : h('p', null, x));
  $('main').replaceChildren(h('article.box.rules', null, h('h1', null, r.title), r.sections.map(([name, ...parts]) => h('section', null, h('h2', null, name), parts.map(part)))));
}
const rulesLink = (...label) => h('a.flat', { href: '/rules' + (roomID ? '?room=' + roomID : ''), target: '_blank', rel: 'opener', title: t('rules') }, ...label);
function askName() {
  $('top').replaceChildren(h('span.grow'), rulesLink(t('rules')), langs());
  const go = () => takeName() && enterRoom();
  $('main').replaceChildren(h('section.box', null, h('h1', null, t('title')), nameField(), h('button.big.go', { onclick: go }, t('join'))));
  $('name').onkeydown = (e) => { if (e.key === 'Enter') go(); };
  $('name').focus();
}

// ---------- room ----------
function enterRoom() {
  document.body.classList.add('in-room');
  $('main').replaceChildren(
    h('aside.team.red', { id: 'red' }), h('section', { id: 'center' }, h('div', { id: 'bar' }), h('div', { id: 'board' }), h('div', { id: 'lobby' }, h('div', { id: 'begin' }), h('div', { id: 'setup' })), h('div', { id: 'hostbar' })),
    h('aside.team.blue', { id: 'blue' }), h('footer', { id: 'watchers' }));
  connect();
}

function render(old) {
  $('lost')?.remove();
  sounds(old);
  paint('top', [S.room, me().name, me().team, muted, !!S.game, S.wins], () => [
    home ? h('a.flat', { href: home, title: t('allGames') }, '←') : '',
    h('button.flat', { onclick: copyLink, title: t('copy') }, '🔗 ', h('b', null, S.room)),
    h('span.wins', { title: t('score') }, h('b.r', null, S.wins.red), ' : ', h('b.b', null, S.wins.blue)),
    h('span.grow'),
    rulesLink('?'),
    S.game ? h('button.flat', { onclick: showHistory, title: t('history'), 'aria-label': t('history') }, '☰') : '',
    h('button.flat', { onclick: () => { muted = !muted; store.set('muted', muted ? '1' : '0'); render(S); }, title: t('sound'), 'aria-label': t('sound') }, muted ? '🔇' : '🔊'),
    h('button.flat.nick', { class: me().team, onclick: rename, title: t('rename') }, '✎ ', me().name),
    langs()]);
  for (const team of ['red', 'blue']) teamPanel(team);
  watchers();
  bar();
  board();
  lobby();
  hostBar();
  tick();
}

// flash shows a short large message over the field: the end of the time, the next turn.
let flashTimer;
function flash(team, ...lines) {
  $('flash').className = team;
  $('flash').replaceChildren(...lines.filter(Boolean).map((x) => h('div', null, x)));
  $('flash').hidden = false;
  clearTimeout(flashTimer);
  flashTimer = setTimeout(() => { $('flash').hidden = true; }, 2600);
}

function sounds(old) {
  if (!old || !S.game) return;
  const a = old.game, b = S.game, first = !a || !!a.winner && !b.winner;
  const fresh = first ? [] : b.log.slice(Math.min(0, a.events - b.events) || b.log.length), has = (kind) => fresh.some((e) => e.kind === kind);
  if (has('win')) { $('flash').hidden = true; return beep([523, 0, 0.2], [659, 0.15, 0.2], [784, 0.3, 0.4]); }
  if (has('open')) beep([330, 0, 0.18]);
  if (!b.winner && (first || a.turn !== b.turn)) {
    const mine = me().team === b.turn, late = has('time'), at = late ? 1 : has('open') ? 0.3 : 0;
    if (late) beep([220, 0, 0.4, 0.2, 'sawtooth'], [156, 0.42, 0.5, 0.2, 'sawtooth']); // a horn: the time is over
    if (mine) beep([523, at, 0.18, 0.25, 'triangle'], [659, at + 0.16, 0.18, 0.25, 'triangle'], [784, at + 0.32, 0.4, 0.25, 'triangle']);
    else beep([587, at, 0.2, 0.2, 'triangle'], [440, at + 0.2, 0.35, 0.2, 'triangle']);
    flash(b.turn, late ? t('timeUp') : '', t('turnOf', t(b.turn)), mine ? t('yourTurn') : '');
    if (mine && !muted) navigator.vibrate?.([200, 100, 200]);
  } else if (has('hint')) beep([660, 0], [880, 0.12, 0.25]);
  else if (a && Object.keys(b.picks).length > Object.keys(a.picks).length) beep([520, 0, 0.04, 0.06]);
}

async function copyLink() {
  const link = location.origin + '/r/' + S.room;
  try { await navigator.clipboard.writeText(link); toast(t('copied')); } catch { prompt(t('copy'), link); }
}
function rename() {
  const v = prompt(t('yourName'), me().name)?.trim();
  if (v) { store.set('name', v.slice(0, 20)); send('name', { name: v }); }
}

function playerRow(p) {
  const tools = isHost() && p.id !== S.you;
  return h('div.player', { class: (p.online ? '' : 'away ') + (p.id === S.you ? 'self' : ''), title: p.online ? null : t('away') },
    dot(p.id), h('span.name', null, p.name), p.id === S.you ? h('span.you', null, t('you')) : '',
    p.id === S.host ? h('span', { title: t('host') }, '★') : '',
    p.saw && !p.captain ? h('span', { title: t('saw') }, '👁') : '',
    tools ? h('span.tools', null,
      h('button.flat', { title: t('giveHost'), 'aria-label': t('giveHost'), onclick: () => send('host', { player: p.id }) }, '★'),
      h('button.flat', { title: t('kick'), 'aria-label': t('kick'), onclick: () => confirm(t('sureKick', p.name)) && send('kick', { player: p.id }) }, '✕')) : '');
}

function teamPanel(team) {
  const g = S.game, mine = me(), list = S.players.filter((p) => p.team === team), cap = list.find((p) => p.captain);
  const active = running() && g.turn === team;
  $(team).classList.toggle('active', !!active);
  $(team).classList.toggle('won', g?.winner === team);
  const free = !running() || !mine.team || mine.team === team;
  const canLead = free && (!cap || !cap.online) && !(mine.team === team && mine.captain);
  const hints = (g?.log || []).filter((e) => e.kind === 'hint' && e.team === team);
  paint(team, [list, S.you, S.host, canLead, free, g?.left[team], hints, active], () => [
    h('div.team-head', null, h('h2', null, t(team)), g ? h('span.left', null, g.left[team]) : ''),
    h('div.seat', null, cap ? [h('span.crown', { title: t('captain') }, '♛'), playerRow(cap)] : h('span.dim', null, canLead ? '' : t('noCaptain')),
      canLead ? h('button.join', { onclick: () => send('captain', { team }) }, t('beCaptain')) : ''),
    h('div.players', null, list.filter((p) => !p.captain).map(playerRow),
      free && (mine.team !== team || mine.captain && !running()) ? h('button.join', { onclick: () => send('team', { team }) }, t('bePlayer')) : ''),
    h('div.clock', { 'data-clock': active ? '1' : null }),
    h('div.hints', null, hints.map((e) => h('div', null, e.hint.text, ' ', h('b', null, num(e.hint.number)))))]);
}
const num = (n) => (n < 0 ? '∞' : String(n));

function watchers() {
  const list = S.players.filter((p) => !p.team);
  paint('watchers', [list, S.you, S.host], () => [h('span.dim', null, t('watchers') + ':'), list.length ? list.map(playerRow) : h('span.dim', null, t('nobody')),
    me().team ? h('button.join', { onclick: () => send('team', { team: '' }) }, t('toWatchers')) : '']);
}

// ---------- the turn ----------
const barClock = () => h('span.clock', { 'data-clock': '1' }); // for narrow screens, where the teams are below the field
function bar() {
  const g = S.game, m = me();
  if (!g) return paint('bar', null, () => '');
  $('bar').className = g.winner || g.turn;
  if (g.winner) return paint('bar', ['won', g.winner], () => h('strong.won', null, t('won_' + g.winner)));
  if (g.paused) return paint('bar', 'paused', () => h('strong', null, '⏸ ' + t('paused')));
  const mine = m.team === g.turn;
  if (!g.hint) {
    if (!mine || !m.captain) return paint('bar', ['wait', g.turn], () => [h('strong', null, t(g.turn)), h('span', null, t('capThinks')), barClock()]);
    const word = S.settings.hintMode === 'word';
    return paint('bar', ['hint', g.events, word], () => {
      const input = h('input.hint', { maxlength: 60, placeholder: t(word ? 'hintPlace1' : 'hintPlace2'), 'aria-label': t('yourHint'), autocomplete: 'off', enterkeyhint: 'send' });
      const count = h('select', { 'aria-label': t('number') }, [1, 2, 3, 4, 5, 6, 7, 8, 9, 0, -1].map((n) => h('option', { value: n }, num(n))));
      const go = () => { if (input.value.trim()) send('hint', { text: input.value, number: Number(count.value) }); else input.focus(); };
      input.onkeydown = (e) => { if (e.key === 'Enter') go(); };
      return [h('strong', null, t('yourHint')), h('div.row', null, input, count, h('button.go', { onclick: go }, t('send'))), barClock()];
    });
  }
  const canPick = mine && !m.captain && !m.saw;
  const pass = Object.entries(g.picks).filter(([, c]) => c === -1).map(([p]) => p);
  paint('bar', ['guess', g.hint, g.guesses, canPick, pass, g.agreed === -1, g.agreed !== null, S.players.map((p) => p.name)], () => [
    h('div.now', null, h('span.word', null, g.hint.text), h('span.count', null, num(g.hint.number))),
    h('span', null, g.agreed !== null ? t('agreeing') : canPick ? t('yourGuess') : t('teamGuesses'), ' · ', g.guesses < 0 ? t('noLimit') : t('left', g.guesses)),
    h('button.pass', { disabled: !canPick, class: g.agreed === -1 ? 'agreed' : '', onclick: () => send('pick', { card: -1 }) }, t('endTurn'), ' ', pass.map(dot)), barClock()]);
}

// A long word can break near its middle: after a vowel and before a consonant.
function breakable(word) {
  if (word.length < 9) return word;
  const vowel = /[аеёиоуыэюяіїєaeiouy]/i;
  let best = 0;
  for (let i = 3; i <= word.length - 3; i++) {
    if (vowel.test(word[i - 1]) && !vowel.test(word[i]) && !/[ьъй'’-]/i.test(word[i]) && Math.abs(i - word.length / 2) < Math.abs(best - word.length / 2)) best = i;
  }
  return best ? word.slice(0, best) + '\u00ad' + word.slice(best) : word;
}
// The width of a word relative to the font size, measured with the real font.
const pen = document.createElement('canvas').getContext('2d'), widths = new Map();
function width(word) {
  if (!widths.has(word)) {
    pen.font = `800 100px ${getComputedStyle(document.body).fontFamily}`;
    widths.set(word, Math.max(1.5, pen.measureText(word.toUpperCase()).width / 100));
  }
  return widths.get(word);
}
const SIGN = { red: '◆', blue: '●', black: '✖', neutral: '–' };
function picture(path) {
  let tries = 0;
  const img = h('img', { src: '/pics/' + path, alt: '', draggable: 'false' });
  img.onerror = () => { if (++tries < 4) setTimeout(() => { img.src = `/pics/${path}?${tries}`; }, 1500 * tries); }; // a proxy can limit many requests at once
  return img;
}
let held = false;
function board() {
  const g = S.game;
  $('board').hidden = !g;
  if (!g) return;
  const m = me(), canPick = !g.winner && !g.paused && g.hint && m.team === g.turn && !m.captain && !m.saw;
  $('board').className = (canPick ? 'can-pick ' : '') + (g.paused ? 'is-paused ' : '') + (g.key ? 'key ' : '') + (g.winner ? 'over ' : '') + (g.cards[0].image ? 'pics' : '');
  $('board').style.setProperty('--cols', g.cols);
  $('board').style.setProperty('--rows', g.rows);
  paint('board', [g.cards, g.picks, g.agreed, canPick, S.players.map((p) => p.name)], () => g.cards.map((c, i) => {
    const picks = Object.entries(g.picks).filter(([, x]) => x === i).map(([p]) => p);
    const parts = (c.text || '').split(/[\s-]+/).map(breakable);
    const whole = Math.max(...parts.map((w) => width(w.replace('\u00ad', ''))));
    const piece = Math.max(...parts.flatMap((w) => w.split('\u00ad').map((x, k, a) => width(k < a.length - 1 ? x + '-' : x))));
    return h('button.card', {
      class: [c.color, c.open ? 'open' : '', c.image ? 'pic' : '', g.agreed === i ? 'agreed' : '', picks.includes(S.you) ? 'mine' : ''].join(' '),
      '--whole': whole, '--piece': piece, '--lines': Math.max(1, parts.length), 'aria-label': (c.text || t('picture', i + 1)) + (c.color ? ', ' + c.color : ''), 'data-i': i,
      onclick: () => { if (held) { held = false; return; } if (canPick && !c.open) send('pick', { card: i }); },
    }, c.image ? picture(c.image) : h('span.text', null, (c.text || '').split(/(\s+|-)/).map(breakable).join('')),
    c.color ? h('span.sign', null, SIGN[c.color]) : '', picks.length ? h('span.picks', null, picks.map(dot)) : '');
  }));
}
// Hold a picture to see it large.
let holdTimer;
document.addEventListener('pointerdown', (e) => {
  held = false;
  const img = e.target.closest?.('.card.pic')?.querySelector('img');
  if (img) holdTimer = setTimeout(() => { held = true; $('zoom').replaceChildren(h('img', { src: img.src, alt: '' })); $('zoom').hidden = false; }, 300);
});
for (const ev of ['pointerup', 'pointercancel']) document.addEventListener(ev, () => { clearTimeout(holdTimer); $('zoom').hidden = true; });
document.addEventListener('contextmenu', (e) => { if (e.target.closest?.('.card.pic, #zoom')) e.preventDefault(); });

// ---------- settings ----------
function change(patch, own) {
  if (patch.levels?.length === 0) { painted.delete($('setup')); return lobby(); } // two fast clicks: one level must stay
  S.settings = { ...S.settings, ...patch }; // the next change can come before the answer of the server
  store.set('settings', JSON.stringify({ ...S.settings, ownWords: own ?? store.get('own') ?? '' }));
  send('settings', { settings: own === undefined ? patch : { ...patch, ownWords: own } });
}
const counts = (s) => (s.autoCards ? [Math.max(1, Math.floor(s.rows * s.cols * 8 / 25)), 1, 1] : [s.base, s.extra, s.black]);

const typed = {}; // numbers that are not sent yet
const unfolded = {}; // what the user opened or closed stays so when the part is painted again
function lobby() {
  const s = S.settings, host = isHost();
  $('lobby').hidden = !!running();
  if (running()) { delete unfolded.settings; paint('begin', null, () => ''); return paint('setup', null, () => ''); }
  const present = (team) => S.players.filter((p) => p.team === team && p.online);
  const ready = ['red', 'blue'].every((c) => present(c).some((p) => p.captain) && present(c).some((p) => !p.captain));
  paint('begin', [host, player(S.host)?.name, ready, !!S.game], () => [
    h('div.start', null, host ? h('button.big.go', { disabled: !ready, onclick: () => send('start') }, t(S.game ? 'nextGame' : 'start')) : h('p', null, t('waitHost', player(S.host)?.name)),
      host ? h('button', { onclick: () => send('shuffle') }, '⤨ ' + t('shuffle')) : ''),
    ready ? '' : h('p.dim', null, t('needs'))]);
  // separate: what other players do does not disturb the host who types here
  paint('setup', [s, host, player(S.host)?.name, S.own, S.pool, !!S.game, sets.length], () => {
    const [base, extra, black] = counts(s), all = s.rows * s.cols;
    const off = !host;
    const choice = (name, value, label) => h('button.choice', { disabled: off, 'aria-pressed': String(s[name] === value), onclick: () => change({ [name]: value }) }, label);
    const check = (name, label) => h('label.check', null, h('input', { type: 'checkbox', disabled: off, checked: s[name], onchange: (e) => change({ [name]: e.target.checked }) }), label);
    const number = (name, label, max, min = 0) => {
      const done = (e) => {
        if (painting || typed[name] === undefined) return;
        const text = typed[name], v = Math.round(Number(text));
        delete typed[name];
        if (text !== '' && v >= min && v <= max) change({ [name]: v }); else e.target.value = S.settings[name];
      };
      return h('label.number', null, h('input', { id: 'set-' + name, type: 'number', inputmode: 'numeric', min, max, disabled: off, value: typed[name] ?? s[name],
        oninput: (e) => { typed[name] = e.target.value; }, onchange: done, onblur: done }), label);
    };
    const size = (r, c) => h('button.choice', { disabled: off, 'aria-pressed': String(s.rows === r && s.cols === c), onclick: () => change({ rows: r, cols: c }) }, `${r} × ${c}`);
    const kind = (k) => h('button.choice', { disabled: off, 'aria-pressed': String(s.kind === k), onclick: () => change({ kind: k, sets: sets.filter((x) => x.kind === k).slice(0, 1).map((x) => x.id) }) }, t(k));
    const list = sets.filter((x) => x.kind === s.kind), groups = [...new Set(list.map((x) => x.lang || ''))];
    groups.sort((a, b) => (b === LANG) - (a === LANG) || (a === '') - (b === ''));
    const setBox = (x) => h('label.set', { title: x.kind === 'words' ? x.some.join(', ') : null },
      h('input', { type: 'checkbox', disabled: off, checked: s.sets.includes(x.id), onchange: (e) => change({ sets: e.target.checked ? [...S.settings.sets, x.id] : S.settings.sets.filter((y) => y !== x.id) }) }),
      h('span', null, x.name, x.adult ? h('b.adult', null, t('adult')) : ''), h('small', null, x.size));
    // levels, mix and themes: only for the selected sets that have them
    const chosen = list.filter((x) => s.sets.includes(x.id)), names = ['easy', 'normal', 'hard'];
    const levels = names.filter((l) => chosen.some((x) => x.levels?.[l])), on = levels.filter((l) => s.levels.includes(l));
    const level = (l) => h('label.check', null, h('input', { type: 'checkbox', disabled: off || (on.length === 1 && on[0] === l), checked: s.levels.includes(l),
      onchange: (e) => change({ levels: names.filter((n) => (n === l ? e.target.checked : S.settings.levels.includes(n))) }) }),
      t(l), h('small.dim', null, chosen.reduce((n, x) => n + (x.levels?.[l] || 0), 0)));
    const shares = { easier: { 2: [70, 30], 3: [50, 30, 20] }, harder: { 2: [30, 70], 3: [20, 30, 50] } }[s.mix]?.[on.length]; // as mixShares in deal.go
    const extras = [
      levels.length ? h('div.row.levels', null, h('span', null, t('levels')), levels.map(level)) : '',
      on.length > 1 ? [h('div.row.mixes', null, h('span', null, t('mix')), ['natural', 'easier', 'even', 'harder'].map((m) => choice('mix', m, t(m)))),
        h('p.dim', null, t('mixHelp', shares ? on.map((l, i) => `${t(l)} ${shares[i]} %`).join(', ') : t(s.mix === 'natural' ? 'mixNatural' : 'mixEven')))] : '',
      chosen.some((x) => x.themes) ? check('themes', t('themes', Math.ceil(3 * all / 25))) : '',
      chosen.some((x) => x.adultWords) ? check('noAdult', t('noAdult', chosen.reduce((n, x) => n + (x.adultWords || 0), 0))) : ''];
    return [
      h('details.settings', { open: unfolded.settings ?? !S.game, ontoggle: (e) => { unfolded.settings = e.target.open; } }, h('summary', null, t('settings')),
        off ? h('p.dim', null, t('onlyHost', player(S.host)?.name)) : '',
        h('fieldset', null, h('legend', null, t('cards')), h('div.row', null, kind('words'), kind('pictures')),
          groups.map((g) => [s.kind === 'words' ? h('h3', null, TEXT[LANG].langs[g] || g) : '', h('div.sets', null, list.filter((x) => (x.lang || '') === g).map(setBox))]),
          extras,
          s.kind === 'words' ? h('details', { open: !!unfolded.own, ontoggle: (e) => { e.stopPropagation(); unfolded.own = e.target.open; } }, h('summary', null, t('ownWords'), S.own ? ` (${S.own})` : ''), host ? ownWords() : h('p.dim', null, t('ownCount', S.own))) : h('p.dim', null, t('zoomHelp')),
          h('p', { class: S.pool < all ? 'bad' : 'dim' }, t('pool', S.pool))),
        h('fieldset', null, h('legend', null, t('size')), h('div.row', null, size(5, 5), size(6, 6), number('rows', t('rows'), 8, 3), number('cols', t('cols'), 8, 3)),
          check('autoCards', t('auto')),
          s.autoCards ? '' : h('div.row', null, number('base', t('base'), 31, 1), number('extra', t('extra'), 20), number('black', t('black'), 20)),
          h('p.mix', null, h('b.r', null, '◆ ' + (base + extra)), h('b.b', null, '● ' + base), h('b', null, '✖ ' + black), h('span.dim', null, t('neutral', all - 2 * base - extra - black)))),
        h('fieldset', null, h('legend', null, t('hints')), h('div.row', null, choice('hintMode', 'word', t('hintWord')), choice('hintMode', 'text', t('hintText'))), check('limit', t('limit'))),
        h('fieldset', null, h('legend', null, t('timer')), check('timer', t('timer')),
          s.timer ? [h('div.row', null, number('firstTime', t('firstTime'), 1800), number('captainTime', t('captainTime'), 1800), number('teamTime', t('teamTime'), 1800), number('bonusTime', t('bonusTime'), 1800)), h('p.dim', null, t('zero'))] : ''))];
  });
}
let draft = null; // own words that are not saved yet; the part can be painted again at each moment
function ownWords() {
  const area = h('textarea', { id: 'own', rows: 6, maxlength: 20000, 'aria-label': t('ownWords'), oninput: () => { draft = area.value; } });
  area.value = draft ?? (S.own ? store.get('own') || '' : '');
  return [h('p.dim', null, t('ownHelp')), area, h('button', { onclick: () => { draft = null; store.set('own', area.value); change({}, area.value); } }, t('save'))];
}

function hostBar() {
  const g = S.game, show = isHost() && running();
  paint('hostbar', [show, g?.paused], () => (show ? [
    h('button', { onclick: () => send('pause', { on: !g.paused }) }, g.paused ? '▶ ' + t('resume') : '⏸ ' + t('pause')),
    g.paused ? '' : h('button', { onclick: () => confirm(t('sureSkip')) && send('skip') }, '⏭ ' + t('skip')),
    h('button', { onclick: () => confirm(t('sureStop')) && send('stop') }, '⏹ ' + t('stop'))] : ''));
}

function showHistory() {
  const g = S.game;
  if (!g) return;
  const face = (i) => g.cards[i].text || t('picture', i + 1);
  const box = h('dialog', { onclick: (e) => e.target === box && box.close(), onclose: () => box.remove() }, h('h2', null, t('history')),
    h('ol.log', null, g.log.map((e) => h('li', { class: e.team }, h('b', null, t(e.team)), ' ',
      e.kind === 'hint' ? [h('q', null, e.hint.text), ' ', num(e.hint.number), h('small', null, ' ' + e.by)] : e.kind === 'open' ? [face(e.card), ' ', h('b', { class: 'sign-' + e.color }, SIGN[e.color])] : t('ev_' + e.kind)))),
    h('button', { onclick: () => box.close() }, t('close')));
  document.body.append(box);
  box.showModal();
}

// ---------- clock ----------
let lastBeep = -1;
function tick() {
  const g = S?.game, passed = performance.now() - received;
  const running_ = g && !g.winner && g.clockMs !== null, live = ws?.readyState === 1 && navigator.onLine; // without a connection the clock is only an estimate: no alarm
  const ms = running_ ? Math.max(0, g.clockMs - (g.paused ? 0 : passed)) : 0, sec = Math.ceil(ms / 1000);
  for (const e of document.querySelectorAll('.clock')) {
    const on = running_ && e.dataset.clock;
    e.textContent = on ? `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}` : '';
    e.classList.toggle('late', !!on && sec <= 10);
    e.classList.toggle('last', !!on && sec <= 5 && !g.paused && live);
  }
  if (running_ && !g.paused && live && sec !== lastBeep) {
    const loud = me()?.team === g.turn ? 0.3 : 0.12; // the other team hears it too, but not so loud
    if (sec === 10) beep([880, 0, 0.12, loud, 'triangle'], [880, 0.2, 0.12, loud, 'triangle']);
    if (sec > 0 && sec <= 5) beep([sec > 3 ? 988 : 1319, 0, 0.15, loud, 'triangle'], ...(sec <= 3 ? [[1319, 0.25, 0.15, loud, 'triangle']] : []));
  }
  lastBeep = sec;
}
setInterval(tick, 200);

(async () => {
  try { await readSets(); } catch { /* the lists stay empty */ }
  if (location.pathname === '/rules') rulesPage();
  else if (!roomID) startPage();
  else if (store.get('name')) enterRoom();
  else askName();
})();
