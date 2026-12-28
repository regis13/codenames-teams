import { useEffect, type MouseEvent } from 'react';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Typography from '@mui/material/Typography';
import { SIGN } from './Board';
import { RULES } from './rulesText';
import { TopBar, useLang } from './ui';

const MARK = { own: 'red', other: 'blue', neutral: 'neutral', black: 'black' } as const;

/** The page /rules, in its own tab. */
export function Rules() {
  const r = RULES[useLang().lang];
  useEffect(() => { document.title = 'Codenames: ' + r.title; }, [r]);
  // back to the room: its tab is usually still open, then only this one closes; if not, the room opens here
  const room = (location.search.match(/^\?room=([a-z0-9]+)$/) || [])[1], back = room ? '/r/' + room : '/';
  const close = (e: MouseEvent) => {
    try { if (!opener || opener.closed || opener.location.pathname !== back) return; } catch { return; } // the tab shows another site now
    e.preventDefault();
    opener.focus();
    window.close();
  };
  return (
    <>
      <TopBar><Button variant="text" href={back} onClick={close}>← {r.back}</Button></TopBar>
      <main>
        <Paper variant="outlined" component="article" className="rules">
          <Typography variant="h1">{r.title}</Typography>
          {r.sections.map(([name, ...parts]) => (
            <section key={name}>
              <Typography variant="h2">{name}</Typography>
              {parts.map((x, i) => (x === 'cards'
                ? <ul key={i} className="results">{r.cards.map(([k, title, text]) => <li key={k}><span className={'chip ' + MARK[k]}>{SIGN[MARK[k]]}</span><div><b>{title}</b><div>{text}</div></div></li>)}</ul>
                : Array.isArray(x) ? <ul key={i}>{x.map((y) => <li key={y}>{y}</li>)}</ul> : <p key={i}>{x}</p>))}
            </section>
          ))}
        </Paper>
      </main>
    </>
  );
}
