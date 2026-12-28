import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import HelpIcon from '@mui/icons-material/HelpOutlineOutlined';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { roomID, store, useRoom } from './state';
import { useText } from './text';
import { TopBar, useToast } from './ui';

export const NAME_LENGTH = 20;

function Panel({ children, onSubmit }: { children: ReactNode; onSubmit?: () => void }) {
  const submit = (e: FormEvent) => { e.preventDefault(); onSubmit?.(); };
  return (
    <Paper variant="outlined" component={onSubmit ? 'form' : 'section'} onSubmit={onSubmit && submit} sx={{ width: 'min(420px, 92vw)', mx: 'auto', my: '8vh', p: 3 }}>
      <Stack spacing={2}>{children}</Stack>
    </Paper>
  );
}

export function RulesLink() {
  const { t } = useText();
  return <Button variant="text" href={'/rules' + (roomID ? '?room=' + roomID : '')} target="_blank" rel="opener" startIcon={<HelpIcon />}>{t('rules')}</Button>;
}

function useName() {
  const { t } = useText();
  const input = useRef<HTMLInputElement>(null);
  const take = () => {
    const v = input.current!.value.trim();
    if (!v) { input.current!.focus(); return false; }
    store.set('name', v);
    return true;
  };
  const field = (autoFocus = false) => (
    <TextField id="name" label={t('yourName')} defaultValue={store.get('name') || ''} inputRef={input} autoFocus={autoFocus} fullWidth
      slotProps={{ htmlInput: { maxLength: NAME_LENGTH, autoComplete: 'nickname' } }} />
  );
  return { take, field };
}

export function StartPage() {
  const { t, errors } = useText(), toast = useToast(), { home } = useRoom(), name = useName();
  const [code, setCode] = useState('');
  const create = async () => {
    if (!name.take()) return;
    const r = await fetch('/api/rooms', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: store.get('settings') || '{}' }).catch(() => null);
    if (r?.ok) location.href = '/r/' + (await r.json()).room;
    else toast(r?.status === 503 ? t('roomFull') : errors.action);
  };
  const join = () => {
    const id = (code.trim().toLowerCase().match(/([a-z0-9]{6})\/?$/) || [])[1];
    if (id && name.take()) location.href = '/r/' + id;
  };
  return (
    <>
      <TopBar home={home}><Box sx={{ flex: 1 }} /><RulesLink /></TopBar>
      <main>
        <Panel>
          <Typography variant="h1">{t('title')}</Typography>
          <Typography>{t('intro')}</Typography>
          {name.field()}
          <Button color="go" size="large" onClick={create}>{t('create')}</Button>
          <Typography color="textSecondary">{t('haveCode')}</Typography>
          <Stack direction="row" spacing={1}>
            <TextField id="code" value={code} onChange={(e) => setCode(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') join(); }} sx={{ flex: 1 }}
              slotProps={{ htmlInput: { 'aria-label': t('haveCode'), autoCapitalize: 'none', autoComplete: 'off' } }} />
            <Button onClick={join}>{t('join')}</Button>
          </Stack>
        </Panel>
      </main>
    </>
  );
}

export function AskName({ done }: { done: () => void }) {
  const { t } = useText(), name = useName();
  return (
    <>
      <TopBar><Box sx={{ flex: 1 }} /><RulesLink /></TopBar>
      <main>
        <Panel onSubmit={() => { if (name.take()) done(); }}>
          <Typography variant="h1">{t('title')}</Typography>
          {name.field(true)}
          <Button color="go" size="large" type="submit">{t('join')}</Button>
        </Panel>
      </main>
    </>
  );
}

/** The end of the room for this player. */
export function Message({ why }: { why: 'noRoom' | 'kicked' | 'roomFull' }) {
  const { t } = useText();
  return (
    <>
      <TopBar />
      <main>
        <Panel>
          <Typography variant="h1">{t(why)}</Typography>
          {why !== 'noRoom' && <Button size="large" onClick={() => location.reload()}>{t('again')}</Button>}
          <Button size="large" href="/">{t('toStart')}</Button>
        </Panel>
      </main>
    </>
  );
}
