import { useEffect, useState } from 'react';
import { readSets, enter, onToast, roomID, store, useRoom } from './state';
import { Room } from './Room';
import { Rules } from './Rules';
import { AskName, Message, StartPage } from './Start';
import { useText } from './text';
import { color, keepLang, start, useToast } from './ui';
import './game.css';

function Program() {
  const { ended } = useRoom();
  const { t, errors } = useText(), toast = useToast();
  const [named, setNamed] = useState(!!store.get('name'));
  useEffect(() => onToast((x) => toast(x === 'lost' ? t('lost') : errors[x.error] || errors.action)), [t, errors, toast]);
  useEffect(() => { if (roomID && named) enter(); }, [named]);
  if (location.pathname === '/rules') return <Rules />;
  if (!roomID) return <StartPage />;
  if (!named) return <AskName done={() => setNamed(true)} />;
  return ended ? <Message why={ended} /> : <Room />;
}

// game.css uses the colours of the common look by their names
for (const [name, value] of Object.entries(color)) document.documentElement.style.setProperty('--' + name, value);
// older versions kept the language only for this site
const lang = store.get('lang');
if ((lang === 'uk' || lang === 'ru') && !/(^|; )games-lang=/.test(document.cookie)) keepLang(lang);
store.remove('lang');

readSets().catch(() => { /* the lists stay empty */ }).then(() => start(<Program />));
