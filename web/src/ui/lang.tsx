import { createContext, useContext, type ReactNode } from 'react';

export type Lang = 'uk' | 'ru';
const NAME = 'games-lang';

/** The language of the person: the choice on any of our sites (one cookie for all of them), then the browser, then Ukrainian. */
export function findLang(): Lang {
  const chosen = document.cookie.match(/(?:^|; )games-lang=(uk|ru)(?:;|$)/)?.[1];
  if (chosen) return chosen as Lang;
  for (const l of navigator.languages || []) {
    const c = l.slice(0, 2).toLowerCase();
    if (c === 'uk') return 'uk';
    if (c === 'ru' || c === 'be') return 'ru';
  }
  return 'uk';
}

export function keepLang(lang: Lang) {
  const host = location.hostname, end = `; Path=/; Max-Age=31536000; SameSite=Lax${location.protocol === 'https:' ? '; Secure' : ''}`;
  const parts = host.split('.');
  if (parts.length > 1 && !/^[\d.]+$/.test(host)) { // one.example.org and two.example.org share the cookie of example.org
    document.cookie = `${NAME}=; Path=/; Max-Age=0`;
    document.cookie = `${NAME}=${lang}; Domain=${parts.slice(-2).join('.')}${end}`;
    if (document.cookie.includes(`${NAME}=${lang}`)) return;
  }
  document.cookie = `${NAME}=${lang}${end}`;
}

export const LangContext = createContext<{ lang: Lang; setLang: (l: Lang) => void }>({ lang: 'uk', setLang: () => {} });
export const useLang = () => useContext(LangContext);
export const LangScope = ({ children, ...value }: { lang: Lang; setLang: (l: Lang) => void; children: ReactNode }) => (
  <LangContext.Provider value={value}>{children}</LangContext.Provider>
);
