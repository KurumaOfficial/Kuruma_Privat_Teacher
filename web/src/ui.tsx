import { createContext, useContext, useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { Moon, Sun } from 'lucide-react';
import { langText, readLang, setDocumentLang, type Lang, type TextKey } from './i18n';
import { getTheme, setTheme, subscribeTheme, themeOptions, type ThemePreference } from './theme';

const Locale = createContext<{ lang: Lang; change: (lang: Lang) => void }>({ lang: 'uk', change: () => undefined });
export function LanguageProvider({ children }: { children: ReactNode }) {
  const [lang, change] = useState(readLang);
  useEffect(() => setDocumentLang(lang), [lang]);
  return <Locale.Provider value={{ lang, change }}>{children}</Locale.Provider>;
}
export function useLocale() {
  const { lang, change } = useContext(Locale);
  return { lang, change, t: (key: TextKey) => langText(lang, key) };
}

export function Brand() {
  const { t } = useLocale();
  return <a href="/" className="brand" aria-label="KURUMA Tutor">
    <img className="brand-logo" src="/brand/kuruma-logo.svg" width="435" height="112" alt=""/>
    <span className="brand-sub">{t('brand')}</span>
  </a>;
}
export function LanguagePicker() {
  const { lang, change, t } = useLocale();
  return <div className="langs" role="group" aria-label={t('language')}>
    {(['uk', 'ru'] as const).map((item) => <button key={item} type="button" lang={item}
      className={'lang' + (lang === item ? ' active' : '')} aria-pressed={lang === item} onClick={() => change(item)}>
      {item === 'uk' ? 'УКР' : 'РУС'}
    </button>)}
  </div>;
}

export function ThemePicker() {
  const { t } = useLocale();
  const theme = useSyncExternalStore(subscribeTheme, getTheme);
  const options = { auto: 'themeAuto', light: 'themeLight', dark: 'themeDark' } as const;
  return <label className="theme-picker" title={t('theme')}>
    <Sun size={17} className="theme-sun" aria-hidden="true"/>
    <Moon size={17} className="theme-moon" aria-hidden="true"/>
    <select aria-label={t('theme')} value={theme} onChange={(e) => setTheme(e.target.value as ThemePreference)}>
      {themeOptions.map((option) => <option key={option} value={option}>{t(options[option])}</option>)}
    </select>
  </label>;
}

export function Modal({ children, busy = false, onClose, sheet = false, labelledBy = 'dlg-title', restoreId }: {
  children: ReactNode; busy?: boolean; onClose: () => void; sheet?: boolean; labelledBy?: string; restoreId?: string;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = dialog.current!;
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    el.showModal();
    return () => {
      el.close();
      if (previous?.isConnected && !previous.matches(':disabled')) previous.focus();
      else if (restoreId) document.getElementById(restoreId)?.focus();
    };
  }, [restoreId]);
  return <dialog ref={dialog} className={'dialog native-dialog' + (sheet ? ' time-sheet panel' : '')}
    aria-labelledby={labelledBy} onCancel={(event) => { event.preventDefault(); if (!busy) onClose(); }}>
    {children}
  </dialog>;
}
export function Feedback({ children, error = false }: { children: ReactNode; error?: boolean }) {
  return <p className={'feedback' + (error ? ' error' : '')} role={error ? 'alert' : 'status'}>{children}</p>;
}
