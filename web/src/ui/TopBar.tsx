import type { ReactNode } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { useLang, type Lang } from './lang';
import { color } from './tokens';

/** UK | RU */
export function LangSwitch() {
  const { lang, setLang } = useLang();
  return (
    <Box role="group" aria-label={lang === 'uk' ? 'Мова' : 'Язык'} sx={{ display: 'flex' }}>
      {(['uk', 'ru'] as Lang[]).map((l) => (
        <Button key={l} variant="text" aria-pressed={l === lang} onClick={() => setLang(l)}
          sx={{ minWidth: 40, px: 1, bgcolor: l === lang ? color.line : undefined }}>{l.toUpperCase()}</Button>
      ))}
    </Box>
  );
}

type Props = { home?: string; title?: ReactNode; children?: ReactNode; user?: ReactNode; langs?: boolean };
/** The same bar in each program: ← all games, the name, the actions of the program, the language, the person. */
export function TopBar({ home, title, children, user, langs = true }: Props) {
  const { lang } = useLang();
  return (
    <Box component="header" sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, minHeight: 48, py: 0.5, bgcolor: color.bar,
      pl: 'max(12px, env(safe-area-inset-left))', pr: 'max(12px, env(safe-area-inset-right))' }}>
      {home && <Button variant="text" href={home} aria-label={lang === 'uk' ? 'Усі ігри' : 'Все игры'} sx={{ minWidth: 0 }}>
        ←<Box component="span" sx={{ display: { xs: 'none', sm: 'inline' }, ml: 0.75 }}>{lang === 'uk' ? 'Усі ігри' : 'Все игры'}</Box></Button>}
      {title && <Typography component="span" sx={{ fontWeight: 700, px: 1 }}>{title}</Typography>}
      <Box sx={{ flex: '1 1 auto', display: { xs: children ? 'contents' : 'flex', sm: 'flex' }, flexWrap: 'wrap', alignItems: 'center', gap: 0.5 }}>{children}</Box>
      {langs && <LangSwitch />}
      {user}
    </Box>
  );
}
