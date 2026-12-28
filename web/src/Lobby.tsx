import { useEffect, useRef, useState, type ReactNode } from 'react';
import ExpandIcon from '@mui/icons-material/ExpandMore';
import ShuffleIcon from '@mui/icons-material/Shuffle';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import TextField from '@mui/material/TextField';
import ToggleButton from '@mui/material/ToggleButton';
import Typography from '@mui/material/Typography';
import { change, now, send, store, useRoom, type CardSet, type Level, type Settings, type State } from './state';
import { useText } from './text';

const LEVELS: Level[] = ['easy', 'normal', 'hard'];
type Names<T> = { [K in keyof Settings]: Settings[K] extends T ? K : never }[keyof Settings];

/** Start of the game and the settings, between two games. */
export function Lobby({ S }: { S: State }) {
  const { t } = useText(), host = S.you === S.host, hostName = S.players.find((p) => p.id === S.host)?.name;
  const ready = (['red', 'blue'] as const).every((team) => {
    const present = S.players.filter((p) => p.team === team && p.online);
    return present.some((p) => p.captain) && present.some((p) => !p.captain);
  });
  return (
    <div id="lobby">
      <div className="start">
        {host ? <Button color="go" size="large" className="go" disabled={!ready} onClick={() => send('start')}>{t(S.game ? 'nextGame' : 'start')}</Button> : <p>{t('waitHost', hostName)}</p>}
        {host && <Button onClick={() => send('shuffle')} startIcon={<ShuffleIcon />}>{t('shuffle')}</Button>}
      </div>
      {!ready && <p className="dim">{t('needs')}</p>}
      <SettingsPanel S={S} host={host} hostName={hostName} />
    </div>
  );
}

function Choice({ on, off, onClick, children }: { on: boolean; off: boolean; onClick: () => void; children: ReactNode }) {
  return <ToggleButton value="" size="small" className="choice" selected={on} disabled={off} onClick={onClick}>{children}</ToggleButton>;
}
function Check({ on, off, onChange, children, className = 'check', title }: { on: boolean; off: boolean; onChange: (on: boolean) => void; children: ReactNode; className?: string; title?: string }) {
  return <FormControlLabel className={className} title={title} disabled={off} control={<Checkbox size="small" checked={on} onChange={(e) => onChange(e.target.checked)} />} label={children} />;
}

/** A number that goes to the server when the person leaves the field, presses Enter or uses the arrows. */
function NumberField({ name, label, value, min = 0, max, off }: { name: Names<number>; label: string; value: number; min?: number; max: number; off: boolean }) {
  const input = useRef<HTMLInputElement>(null), typed = useRef<string | null>(null);
  const [text, setText] = useState<string | null>(null);
  const type = (v: string | null) => { typed.current = v; setText(v); };
  const done = () => {
    const last = typed.current, v = Math.round(Number(last));
    if (last === null) return;
    type(null);
    if (last !== '' && v >= min && v <= max) change({ [name]: v });
  };
  useEffect(() => { // onChange of React is the event "input"; the event "change" also comes after a click on the arrows
    const e = input.current!;
    e.addEventListener('change', done);
    return () => e.removeEventListener('change', done);
  });
  return (
    <label className="number">
      <TextField type="number" inputRef={input} value={off ? value : text ?? value} disabled={off} onChange={(e) => type(e.target.value)} onBlur={done}
        slotProps={{ htmlInput: { id: 'set-' + name, inputMode: 'numeric', min, max } }} />
      {label}
    </label>
  );
}

let ownOpen = false; // what the person opened stays open in the next lobby
function SettingsPanel({ S, host, hostName }: { S: State; host: boolean; hostName?: string }) {
  const { t, lang, langs } = useText(), { sets } = useRoom();
  const [open, setOpen] = useState<boolean>(), [own, setOwn] = useState(ownOpen);
  const s = S.settings, off = !host, all = s.rows * s.cols;
  const [base, extra, black] = s.autoCards ? [Math.max(1, Math.floor(all * 8 / 25)), 1, 1] : [s.base, s.extra, s.black];

  const choice = <K extends 'mix' | 'hintMode'>(name: K, value: Settings[K], label: string) => <Choice key={value} on={s[name] === value} off={off} onClick={() => change({ [name]: value })}>{label}</Choice>;
  const check = (name: Names<boolean>, label: string) => <Check on={s[name]} off={off} onChange={(on) => change({ [name]: on })}>{label}</Check>;
  const number = (name: Names<number>, label: string, max: number, min = 0) => <NumberField name={name} label={label} value={s[name]} min={min} max={max} off={off} />;
  const size = (r: number, c: number) => <Choice on={s.rows === r && s.cols === c} off={off} onClick={() => change({ rows: r, cols: c })}>{r} × {c}</Choice>;
  const kind = (k: Settings['kind']) => <Choice on={s.kind === k} off={off} onClick={() => change({ kind: k, sets: sets.filter((x) => x.kind === k).slice(0, 1).map((x) => x.id) })}>{t(k)}</Choice>;

  const list = sets.filter((x) => x.kind === s.kind), groups = [...new Set(list.map((x) => x.lang || ''))];
  groups.sort((a, b) => Number(b === lang) - Number(a === lang) || Number(a === '') - Number(b === ''));
  // several changes can come before the next paint: they start from the settings of this moment
  const setBox = (x: CardSet) => (
    <Check key={x.id} className="set" title={x.kind === 'words' ? x.some?.join(', ') : undefined} on={s.sets.includes(x.id)} off={off}
      onChange={(on) => { const last = now()!.settings.sets.filter((y) => y !== x.id); change({ sets: on ? [...last, x.id] : last }); }}>
      <span>{x.name}{x.adult && <b className="adult">{t('adult')}</b>}</span><small>{x.size}</small>
    </Check>
  );
  // levels, mix and themes: only for the selected sets that have them
  const chosen = list.filter((x) => s.sets.includes(x.id));
  const levels = LEVELS.filter((l) => chosen.some((x) => x.levels?.[l])), on = levels.filter((l) => s.levels.includes(l));
  const level = (l: Level) => (
    <Check key={l} on={s.levels.includes(l)} off={off || on.length === 1 && on[0] === l}
      onChange={(yes) => { const last = now()!.settings.levels; change({ levels: LEVELS.filter((n) => (n === l ? yes : last.includes(n))) }); }}>
      {t(l)} <small>{chosen.reduce((n, x) => n + (x.levels?.[l] || 0), 0)}</small>
    </Check>
  );
  const shares = ({ easier: { 2: [70, 30], 3: [50, 30, 20] }, harder: { 2: [30, 70], 3: [20, 30, 50] } } as Record<string, Record<number, number[]>>)[s.mix]?.[on.length]; // as mixShares in deal.go

  return (
    <Accordion variant="outlined" disableGutters className="settings" expanded={open ?? !S.game} onChange={(_, x) => setOpen(x)}>
      <AccordionSummary expandIcon={<ExpandIcon />}><Typography variant="h3" component="span">{t('settings')}</Typography></AccordionSummary>
      <AccordionDetails>
        {off && <p className="dim">{t('onlyHost', hostName)}</p>}
        <fieldset>
          <legend>{t('cards')}</legend>
          <div className="row">{kind('words')}{kind('pictures')}</div>
          {groups.map((g) => (
            <div key={g}>
              {s.kind === 'words' && <h3>{langs[g] || g}</h3>}
              <div className="sets">{list.filter((x) => (x.lang || '') === g).map(setBox)}</div>
            </div>
          ))}
          {levels.length > 0 && <div className="row levels"><span>{t('levels')}</span>{levels.map(level)}</div>}
          {on.length > 1 && <>
            <div className="row mixes"><span>{t('mix')}</span>{(['natural', 'easier', 'even', 'harder'] as const).map((m) => choice('mix', m, t(m)))}</div>
            <p className="dim">{t('mixHelp', shares ? on.map((l, i) => `${t(l)} ${shares[i]} %`).join(', ') : t(s.mix === 'natural' ? 'mixNatural' : 'mixEven'))}</p>
          </>}
          {chosen.some((x) => x.themes) && check('themes', t('themes', Math.ceil(3 * all / 25)))}
          {S.adult > 0 && check('noAdult', t('noAdult', S.adult))}
          {s.kind === 'words' ? (
            <Accordion variant="outlined" disableGutters className="own" expanded={own} onChange={(_, x) => { ownOpen = x; setOwn(x); }}>
              <AccordionSummary expandIcon={<ExpandIcon />}>{t('ownWords')}{S.own > 0 && ` (${S.own})`}</AccordionSummary>
              <AccordionDetails>{host ? <OwnWords count={S.own} /> : <p className="dim">{t('ownCount', S.own)}</p>}</AccordionDetails>
            </Accordion>
          ) : <p className="dim">{t('zoomHelp')}</p>}
          <p className={S.pool < all ? 'bad' : 'dim'}>{t('pool', S.pool)}</p>
        </fieldset>
        <fieldset>
          <legend>{t('size')}</legend>
          <div className="row">{size(5, 5)}{size(6, 6)}{number('rows', t('rows'), 8, 3)}{number('cols', t('cols'), 8, 3)}</div>
          {check('autoCards', t('auto'))}
          {!s.autoCards && <div className="row">{number('base', t('base'), 31, 1)}{number('extra', t('extra'), 20)}{number('black', t('black'), 20)}</div>}
          <p className="mix"><b className="r">◆ {base + extra}</b><b className="b">● {base}</b><b>✖ {black}</b><span className="dim">{t('neutral', all - 2 * base - extra - black)}</span></p>
        </fieldset>
        <fieldset>
          <legend>{t('hints')}</legend>
          <div className="row">{choice('hintMode', 'word', t('hintWord'))}{choice('hintMode', 'text', t('hintText'))}</div>
          {check('limit', t('limit'))}
        </fieldset>
        <fieldset>
          <legend>{t('timer')}</legend>
          {check('timer', t('timer'))}
          {s.timer && <>
            <div className="row">{number('firstTime', t('firstTime'), 1800)}{number('captainTime', t('captainTime'), 1800)}{number('teamTime', t('teamTime'), 1800)}{number('bonusTime', t('bonusTime'), 1800)}</div>
            <p className="dim">{t('zero')}</p>
          </>}
        </fieldset>
      </AccordionDetails>
    </Accordion>
  );
}

let draft: string | null = null; // own words that are not saved yet; the lobby can disappear at each moment
function OwnWords({ count }: { count: number }) {
  const { t } = useText();
  const [text, setText] = useState(draft ?? (count ? store.get('own') || '' : ''));
  const save = () => { draft = null; store.set('own', text); change({}, text); };
  return (
    <>
      <p className="dim">{t('ownHelp')}</p>
      <TextField id="own" multiline rows={6} fullWidth value={text} onChange={(e) => { draft = e.target.value; setText(draft); }} slotProps={{ htmlInput: { maxLength: 20000, 'aria-label': t('ownWords') } }} />
      <Button onClick={save}>{t('save')}</Button>
    </>
  );
}
