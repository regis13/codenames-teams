import { StrictMode, useCallback, useMemo, useState, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import createCache from '@emotion/cache';
import { CacheProvider } from '@emotion/react';
import CssBaseline from '@mui/material/CssBaseline';
import { ThemeProvider } from '@mui/material/styles';
import { ConfirmScope } from './confirm';
import { findLang, keepLang, LangScope, type Lang } from './lang';
import { theme } from './theme';
import { ToastScope } from './toast';

export * from './confirm';
export * from './lang';
export * from './theme';
export * from './toast';
export * from './tokens';
export * from './TopBar';

function Frame({ children }: { children: ReactNode }) {
  const [lang, set] = useState<Lang>(() => { const l = findLang(); document.documentElement.lang = l; return l; });
  const setLang = useCallback((l: Lang) => { keepLang(l); document.documentElement.lang = l; set(l); }, []);
  // The server puts a new nonce into each page: <meta name="csp-nonce" content="…">. The style tags of the components need it.
  const cache = useMemo(() => createCache({ key: 'ui', nonce: document.querySelector<HTMLMetaElement>('meta[name=csp-nonce]')?.content || undefined }), []);
  return (
    <CacheProvider value={cache}>
      <ThemeProvider theme={theme}>
        <CssBaseline enableColorScheme />
        <LangScope lang={lang} setLang={setLang}>
          <ConfirmScope><ToastScope>{children}</ToastScope></ConfirmScope>
        </LangScope>
      </ThemeProvider>
    </CacheProvider>
  );
}

/** Shows the program in <div id="root"> with the common theme, language, messages and questions. */
export function start(program: ReactNode) {
  createRoot(document.getElementById('root')!).render(<StrictMode><Frame>{program}</Frame></StrictMode>);
}
