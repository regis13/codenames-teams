import { useEffect, useRef, useState } from 'react';
import EditIcon from '@mui/icons-material/Edit';
import HelpIcon from '@mui/icons-material/HelpOutlineOutlined';
import HistoryIcon from '@mui/icons-material/History';
import LinkIcon from '@mui/icons-material/Link';
import PauseIcon from '@mui/icons-material/Pause';
import PlayIcon from '@mui/icons-material/PlayArrow';
import SkipIcon from '@mui/icons-material/SkipNext';
import SoundIcon from '@mui/icons-material/VolumeUp';
import MutedIcon from '@mui/icons-material/VolumeOff';
import StopIcon from '@mui/icons-material/Stop';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import IconButton from '@mui/material/IconButton';
import Select from '@mui/material/Select';
import TextField from '@mui/material/TextField';
import useMediaQuery from '@mui/material/useMediaQuery';
import { Board, Dot, SIGN } from './Board';
import { Lobby } from './Lobby';
import { NAME_LENGTH } from './Start';
import { mute, myself, now, roomID, running, send, store, useClock, useRoom, type Game, type Player, type State, type Team } from './state';
import { useText } from './text';
import { TopBar, useConfirm, useToast } from './ui';

const num = (n: number) => (n < 0 ? '∞' : String(n));

export function Room() {
  const { S, lost, flash } = useRoom(), { t } = useText();
  return (
    <>
      {S ? <Top S={S} /> : <TopBar />}
      {S && (
        <main className="room">
          <TeamPanel S={S} team="red" />
          <section id="center">
            {S.game && <Bar S={S} g={S.game} />}
            {S.game && <Board S={S} g={S.game} />}
            {!running(S) && <Lobby S={S} />}
            <HostBar S={S} />
          </section>
          <TeamPanel S={S} team="blue" />
          <Watchers S={S} />
        </main>
      )}
      {lost > 0 && <div className="lost" role="alert">{t('lost')} {lost > 4 && <Button onClick={() => location.reload()}>{t('reload')}</Button>}</div>}
      <div id="flash" className={flash?.team} role="status" aria-live="assertive" hidden={!flash}>
        {flash && <>{flash.late && <div>{t('timeUp')}</div>}<div>{t('turnOf', t(flash.team))}</div>{flash.mine && <div>{t('yourTurn')}</div>}</>}
      </div>
    </>
  );
}

// ---------- the bar at the top ----------
function Top({ S }: { S: State }) {
  const { t } = useText(), { home, muted } = useRoom(), toast = useToast();
  const wide = useMediaQuery('(min-width: 821px)');
  const [open, setOpen] = useState<'name' | 'link' | 'history' | null>(null);
  const link = location.origin + '/r/' + S.room, close = () => setOpen(null);
  const copy = async () => {
    try { await navigator.clipboard.writeText(link); toast(t('copied')); } catch { setOpen('link'); }
  };
  return (
    <>
      <TopBar home={home} langs={wide}>
        <Button variant="text" onClick={copy} title={t('copy')} startIcon={<LinkIcon />}>{S.room}</Button>
        <span className="wins" title={t('score')}><b className="r">{S.wins.red}</b> : <b className="b">{S.wins.blue}</b></span>
        <Box sx={{ flex: 1 }} />
        <IconButton href={`/rules?room=${roomID}`} target="_blank" rel="opener" title={t('rules')} aria-label={t('rules')}><HelpIcon /></IconButton>
        {S.game && <IconButton onClick={() => setOpen('history')} title={t('history')} aria-label={t('history')}><HistoryIcon /></IconButton>}
        <IconButton onClick={mute} title={t('sound')} aria-label={t('sound')} aria-pressed={!muted}>{muted ? <MutedIcon /> : <SoundIcon />}</IconButton>
        <Button variant="text" className={'nick ' + myself(S).team} onClick={() => setOpen('name')} title={t('rename')} startIcon={<EditIcon />}>{myself(S).name}</Button>
      </TopBar>
      <Rename open={open === 'name'} name={myself(S).name} close={close} />
      <Dialog open={open === 'link'} onClose={close} fullWidth maxWidth="xs">
        <DialogTitle>{t('copy')}</DialogTitle>
        <DialogContent><TextField fullWidth autoFocus value={link} onFocus={(e) => e.target.select()} slotProps={{ htmlInput: { readOnly: true, 'aria-label': t('copy') } }} /></DialogContent>
        <DialogActions><Button onClick={close}>{t('close')}</Button></DialogActions>
      </Dialog>
      {S.game && <History open={open === 'history'} g={S.game} close={close} />}
    </>
  );
}

function Rename({ open, name, close }: { open: boolean; name: string; close: () => void }) {
  const { t } = useText(), input = useRef<HTMLInputElement>(null);
  const save = () => {
    const v = input.current!.value.trim();
    if (v) { store.set('name', v); send('name', { name: v }); }
    close();
  };
  return (
    <Dialog open={open} onClose={close} fullWidth maxWidth="xs">
      <form onSubmit={(e) => { e.preventDefault(); save(); }}>
        <DialogTitle>{t('rename')}</DialogTitle>
        <DialogContent>
          <TextField fullWidth autoFocus defaultValue={name} inputRef={input} slotProps={{ htmlInput: { maxLength: NAME_LENGTH, autoComplete: 'nickname', 'aria-label': t('yourName') } }} />
        </DialogContent>
        <DialogActions><Button variant="text" onClick={close}>{t('close')}</Button><Button color="go" type="submit">{t('save')}</Button></DialogActions>
      </form>
    </Dialog>
  );
}

function History({ open, g, close }: { open: boolean; g: Game; close: () => void }) {
  const { t } = useText();
  const face = (i: number) => g.cards[i].text || t('picture', i + 1);
  return (
    <Dialog open={open} onClose={close} fullWidth maxWidth="sm">
      <DialogTitle>{t('history')}</DialogTitle>
      <DialogContent>
        <ol className="log">
          {g.log.map((e, i) => (
            <li key={g.events - g.log.length + i} className={e.team}>
              <b>{t(e.team)}</b>{' '}
              {e.kind === 'hint' ? <><q>{e.hint!.text}</q> {num(e.hint!.number)}<small> {e.by}</small></>
                : e.kind === 'open' ? <>{face(e.card)} <b className={'sign-' + e.color}>{SIGN[e.color!]}</b></> : t(`ev_${e.kind}`)}
            </li>
          ))}
        </ol>
      </DialogContent>
      <DialogActions><Button onClick={close}>{t('close')}</Button></DialogActions>
    </Dialog>
  );
}

// ---------- teams ----------
function PlayerRow({ S, p }: { S: State; p: Player }) {
  const { t } = useText(), confirm = useConfirm();
  const kick = async () => { if (await confirm({ title: t('sureKick', p.name), yes: t('kick'), danger: true })) send('kick', { player: p.id }); };
  return (
    <div className={`player ${p.online ? '' : 'away'} ${p.id === S.you ? 'self' : ''}`} title={p.online ? undefined : t('away')}>
      <Dot S={S} id={p.id} /><span className="name">{p.name}</span>
      {p.id === S.you && <span className="you">{t('you')}</span>}
      {p.id === S.host && <span title={t('host')}>★</span>}
      {p.saw && !p.captain && <span title={t('saw')}>👁</span>}
      {S.you === S.host && p.id !== S.you && (
        <span className="tools">
          <button type="button" title={t('giveHost')} aria-label={t('giveHost')} onClick={() => send('host', { player: p.id })}>★</button>
          <button type="button" title={t('kick')} aria-label={t('kick')} onClick={kick}>✕</button>
        </span>
      )}
    </div>
  );
}

function Join({ label, onClick }: { label: string; onClick: () => void }) {
  return <Button variant="outlined" size="small" className="join" onClick={onClick}>{label}</Button>;
}

/** The clock is in the panel of the team, and on narrow screens, where the teams are below the field, in the bar over the field. */
function Clock({ active = true }: { active?: boolean }) {
  const clock = useClock(), c = active ? clock : null;
  return <span className={`clock ${c?.late ? 'late' : ''} ${c?.last ? 'last' : ''}`}>{c?.text}</span>;
}

function TeamPanel({ S, team }: { S: State; team: Team }) {
  const { t } = useText();
  const g = S.game, mine = myself(S), list = S.players.filter((p) => p.team === team), cap = list.find((p) => p.captain);
  const active = running(S) && g!.turn === team;
  const free = !running(S) || !mine.team || mine.team === team;
  const canLead = free && (!cap || !cap.online) && !(mine.team === team && mine.captain);
  return (
    <aside id={team} className={`team ${team} ${active ? 'active' : ''} ${g?.winner === team ? 'won' : ''}`}>
      <div className="team-head"><h2>{t(team)}</h2>{g && <span className="left">{g.left[team]}</span>}</div>
      <div className="seat">
        {cap ? <><span className="crown" title={t('captain')}>♛</span><PlayerRow S={S} p={cap} /></> : !canLead && <span className="dim">{t('noCaptain')}</span>}
        {canLead && <Join label={t('beCaptain')} onClick={() => send('captain', { team })} />}
      </div>
      <div className="players">
        {list.filter((p) => !p.captain).map((p) => <PlayerRow key={p.id} S={S} p={p} />)}
        {free && (mine.team !== team || mine.captain && !running(S)) && <Join label={t('bePlayer')} onClick={() => send('team', { team })} />}
      </div>
      <Clock active={active} />
      <div className="hints">
        {g?.log.map((e, i) => e.kind === 'hint' && e.team === team && <div key={g.events - g.log.length + i}>{e.hint!.text} <b>{num(e.hint!.number)}</b></div>)}
      </div>
    </aside>
  );
}

function Watchers({ S }: { S: State }) {
  const { t } = useText(), list = S.players.filter((p) => !p.team);
  return (
    <footer id="watchers">
      <span className="dim">{t('watchers')}:</span>
      {list.length ? list.map((p) => <PlayerRow key={p.id} S={S} p={p} />) : <span className="dim">{t('nobody')}</span>}
      {myself(S).team && <Join label={t('toWatchers')} onClick={() => send('team', { team: '' })} />}
    </footer>
  );
}

// ---------- the turn ----------
function Bar({ S, g }: { S: State; g: Game }) {
  const { t } = useText(), m = myself(S);
  const content = () => {
    if (g.winner) return <strong className="won">{t(`won_${g.winner}`)}</strong>;
    if (g.paused) return <strong>⏸ {t('paused')}</strong>;
    if (!g.hint) {
      if (m.team === g.turn && m.captain) return <HintForm key={g.events} turn={`${g.events} ${g.cards.map((c) => c.text ?? c.image).join()}`} word={S.settings.hintMode === 'word'} />;
      return <><strong>{t(g.turn)}</strong><span>{t('capThinks')}</span><Clock /></>;
    }
    const canPick = m.team === g.turn && !m.captain && !m.saw, pass = Object.entries(g.picks).filter(([, c]) => c === -1).map(([p]) => p);
    return (
      <>
        <div className="now"><span>{g.hint.text}</span><span className="count">{num(g.hint.number)}</span></div>
        <span>{g.agreed !== null ? t('agreeing') : canPick ? t('yourGuess') : t('teamGuesses')} · {g.guesses < 0 ? t('noLimit') : t('left', g.guesses)}</span>
        <Button className={'pass ' + (g.agreed === -1 ? 'agreed' : '')} disabled={!canPick} onClick={() => send('pick', { card: -1 })}
          endIcon={pass.length > 0 && <span className="passing">{pass.map((p) => <Dot key={p} S={S} id={p} />)}</span>}>{t('endTurn')}</Button>
        <Clock />
      </>
    );
  };
  return <div id="bar" className={g.winner || g.turn}>{content()}</div>;
}

// The hint that is not sent yet: a pause removes the form, but not the text.
let draft = { turn: '', text: '', count: 1 };
function HintForm({ word, turn }: { word: boolean; turn: string }) {
  const { t } = useText(), input = useRef<HTMLInputElement>(null);
  const [text, setText] = useState(draft.turn === turn ? draft.text : ''), [count, setCount] = useState(draft.turn === turn ? draft.count : 1);
  useEffect(() => { draft = { turn, text, count }; }, [turn, text, count]);
  const go = () => { if (text.trim()) send('hint', { text, number: count }); else input.current!.focus(); };
  return (
    <>
      <strong>{t('yourHint')}</strong>
      <div className="row">
        <TextField className="hint" inputRef={input} value={text} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') go(); }} placeholder={t(word ? 'hintPlace1' : 'hintPlace2')}
          slotProps={{ htmlInput: { maxLength: 60, autoComplete: 'off', enterKeyHint: 'send', 'aria-label': t('yourHint') } }} />
        <Select native value={count} onChange={(e) => setCount(Number(e.target.value))} slotProps={{ input: { 'aria-label': t('number') } }}>
          {[1, 2, 3, 4, 5, 6, 7, 8, 9, 0, -1].map((n) => <option key={n} value={n}>{num(n)}</option>)}
        </Select>
        <Button color="go" className="go" onClick={go}>{t('send')}</Button>
      </div>
      <Clock />
    </>
  );
}

function HostBar({ S }: { S: State }) {
  const { t } = useText(), confirm = useConfirm(), g = S.game;
  if (S.you !== S.host || !running(S)) return null;
  // the game can end or change its turn while the question is open
  const skip = async () => { const { events } = g!; if (await confirm({ title: t('sureSkip'), yes: t('skip') }) && now()?.game?.events === events) send('skip'); };
  const stop = async () => { if (await confirm({ title: t('sureStop'), yes: t('stop'), danger: true })) send('stop'); };
  return (
    <div id="hostbar">
      <Button onClick={() => send('pause', { on: !g!.paused })} startIcon={g!.paused ? <PlayIcon /> : <PauseIcon />}>{t(g!.paused ? 'resume' : 'pause')}</Button>
      {!g!.paused && <Button onClick={skip} startIcon={<SkipIcon />}>{t('skip')}</Button>}
      <Button onClick={stop} startIcon={<StopIcon />}>{t('stop')}</Button>
    </div>
  );
}
