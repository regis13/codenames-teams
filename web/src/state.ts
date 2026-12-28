// The connection with the room, its last state, the sounds and the clock. The components read it with useRoom() and useClock().
import { useSyncExternalStore } from 'react';

// ---------- memory of the browser ----------
export const store = {
  get(k: string) { try { return localStorage.getItem('cn-' + k); } catch { return null; } },
  set(k: string, v: string) { try { localStorage.setItem('cn-' + k, v); } catch { /* private mode */ } },
  remove(k: string) { try { localStorage.removeItem('cn-' + k); } catch { /* private mode */ } },
};

// ---------- what the server sends ----------
export type Team = 'red' | 'blue';
export type Colour = Team | 'black' | 'neutral';
export type Level = 'easy' | 'normal' | 'hard';
export type Kind = 'words' | 'pictures';
export type CardSet = {
  id: string; kind: Kind; name: string; lang?: string; adult?: boolean; size: number; some: string[] | null; levels?: Partial<Record<Level, number>>; themes?: boolean;
};
export type Settings = {
  kind: Kind; sets: string[]; levels: Level[]; mix: 'natural' | 'easier' | 'even' | 'harder'; themes: boolean; noAdult: boolean; ownWords: string;
  rows: number; cols: number; autoCards: boolean; base: number; extra: number; black: number; hintMode: 'word' | 'text'; limit: boolean;
  timer: boolean; firstTime: number; captainTime: number; teamTime: number; bonusTime: number;
};
export type Player = { id: string; name: string; team: Team | ''; captain?: boolean; online: boolean; saw?: boolean };
export type Card = { text?: string; image?: string; color?: Colour | ''; open?: boolean };
export type Hint = { text: string; number: number };
export type Event = { kind: 'hint' | 'open' | 'pass' | 'limit' | 'time' | 'skip' | 'win'; team: Team; hint?: Hint; card: number; color?: Colour; by?: string };
export type Game = {
  cards: Card[]; left: Record<Team, number>; turn: Team; hint: Hint | null; guesses: number; picks: Record<string, number>; agreed: number | null; clockMs: number | null;
  paused: boolean; winner: Team | ''; log: Event[]; events: number; rows: number; cols: number; key: boolean;
};
export type State = {
  room: string; you: string; host: string; players: Player[]; settings: Settings; own: number; pool: number; adult: number; lib: number; wins: Record<Team, number>; game: Game | null;
};
export type Flash = { team: Team; late: boolean; mine: boolean };
type View = { S: State | null; sets: CardSet[]; home: string; muted: boolean; lost: number; flash: Flash | null; ended: 'noRoom' | 'kicked' | 'roomFull' | null };

export const roomID = (location.pathname.match(/^\/r\/([a-z0-9]+)$/) || [])[1];
export const running = (s: State) => !!s.game && !s.game.winner;
export const myself = (s: State) => s.players.find((p) => p.id === s.you)!;

let view: View = { S: null, sets: [], home: '', muted: store.get('muted') === '1', lost: 0, flash: null, ended: null };
const listeners = new Set<() => void>();
const subscribe = (f: () => void) => { listeners.add(f); return () => { listeners.delete(f); }; };
function show(patch: Partial<View>) {
  view = { ...view, ...patch };
  for (const f of listeners) f();
}
export const useRoom = () => useSyncExternalStore(subscribe, () => view);
/** The state at this moment: an event can come before the next paint. */
export const now = () => view.S;

let toast: (text: { error: string } | 'lost') => void = () => {};
export function onToast(f: typeof toast) { toast = f; return () => { toast = () => {}; }; }

let lib = 0;
export async function readSets() {
  const answer = await (await fetch('/api/sets')).json();
  lib = answer.lib;
  show({ sets: answer.sets, home: answer.home });
}

// ---------- sound ----------
let audio: AudioContext | undefined;
for (const ev of ['pointerdown', 'keydown']) document.addEventListener(ev, () => { audio ??= new AudioContext(); audio.resume(); }, { passive: true });
type Note = [frequency: number, at: number, length?: number, volume?: number, type?: OscillatorType];
function beep(...notes: Note[]) {
  const a = audio;
  if (view.muted || !a || a.state !== 'running') return;
  notes.forEach(([freq, at, length = 0.12, volume = 0.14, type = 'sine']) => {
    const o = a.createOscillator(), g = a.createGain(), s = a.currentTime + at;
    o.frequency.value = freq; o.type = type;
    g.gain.setValueAtTime(volume, s);
    g.gain.exponentialRampToValueAtTime(0.0001, s + length);
    o.connect(g).connect(a.destination);
    o.start(s); o.stop(s + length);
  });
}
export function mute() {
  store.set('muted', view.muted ? '0' : '1');
  show({ muted: !view.muted });
}

// flash shows a short large message over the field: the end of the time, the next turn.
let flashTimer: number | undefined;
function flash(f: Flash | null) {
  clearTimeout(flashTimer);
  if (f) flashTimer = window.setTimeout(() => flash(null), 2600);
  if (f !== view.flash) show({ flash: f });
}

function sounds(old: State | null, next: State) {
  if (!old || !next.game) return;
  const a = old.game, b = next.game, first = !a || !!a.winner && !b.winner;
  const fresh = first ? [] : b.log.slice(Math.min(0, a.events - b.events) || b.log.length), has = (kind: Event['kind']) => fresh.some((e) => e.kind === kind);
  if (has('win')) { flash(null); return beep([523, 0, 0.2], [659, 0.15, 0.2], [784, 0.3, 0.4]); }
  if (has('open')) beep([330, 0, 0.18]);
  if (!b.winner && (first || a.turn !== b.turn)) {
    const mine = myself(next).team === b.turn, late = has('time'), at = late ? 1 : has('open') ? 0.3 : 0;
    if (late) beep([220, 0, 0.4, 0.2, 'sawtooth'], [156, 0.42, 0.5, 0.2, 'sawtooth']); // a horn: the time is over
    if (mine) beep([523, at, 0.18, 0.25, 'triangle'], [659, at + 0.16, 0.18, 0.25, 'triangle'], [784, at + 0.32, 0.4, 0.25, 'triangle']);
    else beep([587, at, 0.2, 0.2, 'triangle'], [440, at + 0.2, 0.35, 0.2, 'triangle']);
    flash({ team: b.turn, late, mine });
    if (mine && !view.muted) navigator.vibrate?.([200, 100, 200]);
  } else if (has('hint')) beep([660, 0], [880, 0.12, 0.25]);
  else if (a && Object.keys(b.picks).length > Object.keys(a.picks).length) beep([520, 0, 0.04, 0.06]);
}

// ---------- connection ----------
let ws: WebSocket | null = null, fails = 0, retry: number | undefined, stopped = true;
let received = 0; // performance.now() of the last state
let confirmed: Settings | null = null; // the settings that the server has
export const enter = () => { if (!ws) connect(); };
function connect() {
  stopped = false;
  clearTimeout(retry);
  const scheme = location.protocol === 'https:' ? 'wss://' : 'ws://';
  const socket = ws = new WebSocket(`${scheme}${location.host}/ws/${roomID}`);
  socket.onopen = () => socket.send(JSON.stringify({ type: 'hello', name: store.get('name') || '' }));
  socket.onmessage = (e) => {
    if (socket !== ws) return;
    const m = JSON.parse(e.data);
    if (m.type === 'error') {
      if (view.S && confirmed) show({ S: { ...view.S, settings: confirmed } }); // a refused setting goes back
      return toast({ error: m.error });
    }
    fails = 0;
    const old = view.S, next = m as State;
    confirmed = next.settings; received = performance.now();
    show({ S: next, lost: 0 });
    sounds(old, next);
    tick();
    if (next.lib !== lib) { // the words changed on the server
      lib = next.lib;
      readSets().catch(() => { lib = -1; });
    }
  };
  socket.onclose = (e) => {
    if (socket !== ws) return;
    const final = ({ 4404: 'noRoom', 4403: 'kicked', 4429: 'roomFull' } as const)[e.code];
    if (final) {
      stopped = true;
      flash(null);
      return show({ ended: final, S: null, lost: 0 }); // the end of the room for this player
    }
    fails++;
    show({ lost: fails });
    retry = window.setTimeout(connect, Math.min(400 * 2 ** fails, 5000));
  };
}
// readyState 2 = the server closes it now: onclose must read the code first
const wake = () => { if (!document.hidden && view.S && !stopped && ws && ws.readyState === 3) connect(); };
document.addEventListener('visibilitychange', wake);
window.addEventListener('online', wake);
window.addEventListener('pageshow', wake);

export function send(type: string, more?: object) {
  if (ws?.readyState === 1) ws.send(JSON.stringify({ type, ...more }));
  else if (!stopped) toast('lost');
}

/** Changes settings of the room. The next change can come before the answer of the server. */
export function change(patch: Partial<Settings>, own?: string) {
  const S = view.S;
  if (!S || patch.levels?.length === 0) return show({}); // two fast clicks: one level must stay
  const settings = { ...S.settings, ...patch };
  show({ S: { ...S, settings } });
  store.set('settings', JSON.stringify({ ...settings, ownWords: own ?? store.get('own') ?? '' }));
  send('settings', { settings: own === undefined ? patch : { ...patch, ownWords: own } });
}

// ---------- clock ----------
type Clock = { text: string; late: boolean; last: boolean };
let clock: Clock = { text: '', late: false, last: false }, lastBeep = -1;
const watching = new Set<() => void>();
const watch = (f: () => void) => { watching.add(f); return () => { watching.delete(f); }; };
export const useClock = () => useSyncExternalStore(watch, () => clock);
function tick() {
  const S = view.S, g = S?.game, on = !!g && !g.winner && g.clockMs !== null;
  const live = ws?.readyState === 1 && navigator.onLine; // without a connection the clock is only an estimate: no alarm
  const ms = on ? Math.max(0, g.clockMs! - (g.paused ? 0 : performance.now() - received)) : 0, sec = Math.ceil(ms / 1000);
  const next = {
    text: on ? `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}` : '', late: on && sec <= 10, last: on && sec <= 5 && !g.paused && live,
  };
  if (next.text !== clock.text || next.late !== clock.late || next.last !== clock.last) {
    clock = next;
    for (const f of watching) f();
  }
  if (on && !g.paused && live && sec !== lastBeep) {
    const loud = myself(S!).team === g.turn ? 0.3 : 0.12; // the other team hears it too, but not so loud
    if (sec === 10) beep([880, 0, 0.12, loud, 'triangle'], [880, 0.2, 0.12, loud, 'triangle']);
    if (sec > 0 && sec <= 5) beep([sec > 3 ? 988 : 1319, 0, 0.15, loud, 'triangle'], ...(sec <= 3 ? [[1319, 0.25, 0.15, loud, 'triangle'] as Note] : []));
  }
  lastBeep = sec;
}
setInterval(tick, 200);
