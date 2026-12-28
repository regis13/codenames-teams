import { useEffect, useState, type CSSProperties } from 'react';
import { myself, send, type Card, type Colour, type Game, type State } from './state';
import { useText } from './text';
import { font } from './ui';

export const SIGN: Record<Colour, string> = { red: '◆', blue: '●', black: '✖', neutral: '–' };
const DOTS = ['#f6c945', '#7ed957', '#c78bff', '#ff9f45', '#4de0d0', '#ff7ac0', '#a8b4ff', '#d8ff6b', '#ffb3a7', '#9adfff', '#e0c097', '#b0ffb8'];
const vars = (v: Record<string, string | number>) => v as CSSProperties;
/** The coloured point of a player. */
export const Dot = ({ S, id }: { S: State; id: string }) => (
  <i className="dot" style={vars({ '--c': DOTS[(parseInt(id.slice(1), 10) - 1) % DOTS.length] })} title={S.players.find((p) => p.id === id)?.name} />
);

// A long word can break near its middle: after a vowel and before a consonant.
function breakable(word: string) {
  if (word.length < 9) return word;
  const vowel = /[аеёиоуыэюяіїєaeiouy]/i;
  let best = 0;
  for (let i = 3; i <= word.length - 3; i++) {
    if (vowel.test(word[i - 1]) && !vowel.test(word[i]) && !/[ьъй'’-]/i.test(word[i]) && Math.abs(i - word.length / 2) < Math.abs(best - word.length / 2)) best = i;
  }
  return best ? word.slice(0, best) + '\u00ad' + word.slice(best) : word;
}
// The width of a word relative to the font size, measured with the real font.
const pen = document.createElement('canvas').getContext('2d')!, widths = new Map<string, number>();
function width(word: string) {
  let w = widths.get(word);
  if (w === undefined) {
    pen.font = `800 100px ${font}`;
    widths.set(word, w = Math.max(1.5, pen.measureText(word.toUpperCase()).width / 100));
  }
  return w;
}
function sizes(text: string) {
  const parts = text.split(/[\s-]+/).map(breakable);
  return vars({
    '--whole': Math.max(...parts.map((w) => width(w.replace('\u00ad', '')))),
    '--piece': Math.max(...parts.flatMap((w) => w.split('\u00ad').map((x, k, a) => width(k < a.length - 1 ? x + '-' : x)))),
    '--lines': Math.max(1, parts.length),
  });
}

function Picture({ path }: { path: string }) {
  const [tries, setTries] = useState({ failed: 0, shown: 0 });
  const { failed, shown } = tries;
  useEffect(() => { // a proxy can limit many requests at once
    if (failed === shown || failed > 3) return;
    const timer = setTimeout(() => setTries({ failed, shown: failed }), 1500 * failed);
    return () => clearTimeout(timer);
  }, [failed, shown]);
  return <img src={'/pics/' + path + (shown ? '?' + shown : '')} alt="" draggable={false} onError={() => setTries({ failed: shown + 1, shown })} />;
}

let held = false; // the click at the end of a long press selects nothing
/** Hold a picture to see it large. */
function Zoom() {
  const [src, setSrc] = useState('');
  useEffect(() => {
    let timer: number | undefined;
    const down = (e: PointerEvent) => {
      held = false;
      clearTimeout(timer);
      const img = (e.target as Element).closest?.('.card.pic')?.querySelector('img');
      if (img) timer = window.setTimeout(() => { held = true; setSrc(img.src); }, 300);
    };
    const up = () => { clearTimeout(timer); setSrc(''); };
    const menu = (e: Event) => { if ((e.target as Element).closest?.('.card.pic, .zoom')) e.preventDefault(); };
    document.addEventListener('pointerdown', down);
    document.addEventListener('pointerup', up);
    document.addEventListener('pointercancel', up);
    document.addEventListener('contextmenu', menu);
    return () => {
      clearTimeout(timer);
      document.removeEventListener('pointerdown', down);
      document.removeEventListener('pointerup', up);
      document.removeEventListener('pointercancel', up);
      document.removeEventListener('contextmenu', menu);
    };
  }, []);
  return src ? <div className="zoom"><img src={src} alt="" /></div> : null;
}

export function Board({ S, g }: { S: State; g: Game }) {
  const m = myself(S), canPick = !g.winner && !g.paused && !!g.hint && m.team === g.turn && !m.captain && !m.saw;
  const names = [canPick && 'can-pick', g.paused && 'is-paused', g.key && 'key', g.winner && 'over', g.cards[0].image && 'pics'].filter(Boolean).join(' ');
  return (
    <>
      <div id="board" className={names} style={vars({ '--cols': g.cols, '--rows': g.rows })}>
        {g.cards.map((c, i) => <OneCard key={i} S={S} g={g} c={c} i={i} canPick={canPick} />)}
      </div>
      <Zoom />
    </>
  );
}

function OneCard({ S, g, c, i, canPick }: { S: State; g: Game; c: Card; i: number; canPick: boolean }) {
  const { t } = useText();
  const picks = Object.entries(g.picks).filter(([, x]) => x === i).map(([p]) => p), text = c.text || '';
  const names = ['card', c.color, c.open && 'open', c.image && 'pic', g.agreed === i && 'agreed', picks.includes(S.you) && 'mine'].filter(Boolean).join(' ');
  const click = () => {
    if (held) { held = false; return; }
    if (canPick && !c.open) send('pick', { card: i });
  };
  return (
    <button type="button" className={names} style={c.image ? undefined : sizes(text)} aria-label={(text || t('picture', i + 1)) + (c.color ? ', ' + c.color : '')} data-i={i} onClick={click}>
      {c.image ? <Picture key={c.image} path={c.image} /> : <span className="text">{text.split(/(\s+|-)/).map(breakable).join('')}</span>}
      {c.color && <span className="sign">{SIGN[c.color]}</span>}
      {picks.length > 0 && <span className="picks">{picks.map((p) => <Dot key={p} S={S} id={p} />)}</span>}
      {g.agreed === i && <i className="fill" key={picks.join()} />}
    </button>
  );
}
