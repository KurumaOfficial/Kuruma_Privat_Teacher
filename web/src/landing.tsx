import { CalendarDays, ClipboardCheck, Clock, Tag } from 'lucide-react';
import { Brand, LanguagePicker, useLocale } from './ui';
import { lessonPrice } from './i18n';
import { WinterDecor } from './season';

export function Header() {
  return <header className="top"><div className="wrap top-inner">
    <Brand/>
    <div className="top-tools"><LanguagePicker/></div>
  </div></header>;
}

export function Overview({ count, winter }: { count?: number; winter: boolean }) {
  const { t } = useLocale();
  return <section className={winter ? 'overview has-winter-decor' : 'overview'}>
    {winter && <WinterDecor/>}
    <div><div className="eyebrow">{t('hero')}</div><h1>{t('title')}</h1><p>{t('description')}</p>
      <div className="hero-price"><Tag className="price-mark" size={16} aria-hidden="true"/><strong>{lessonPrice}</strong>
        <span>{t('perHour')}</span><span className="price-divider" aria-hidden="true"/><span>{t('bothModes')}</span></div>
    </div>
    <div className="summary-mini" role="status">
      <div className="metric"><b>{count ?? '—'}</b><span>{t('availableDays')}</span></div>
      <div className="vline" aria-hidden="true"/>
      <div className="metric"><b>60 <small>{t('minutes')}</small></b><span>{t('durationLabel')}</span></div>
    </div>
  </section>;
}

export function Steps() {
  const { t } = useLocale();
  return <section aria-labelledby="steps-title">
    <h2 className="section-caption" id="steps-title">{t('how')}</h2>
    <div className="steps">
      {([['step1', 'step1Description', CalendarDays], ['step2', 'step2Description', Clock], ['step3', 'step3Description', ClipboardCheck]] as const)
        .map(([title, detail, Icon]) => <div key={title} className="step">
          <span className="step-icon"><Icon size={17} aria-hidden="true"/></span>
          <div><strong>{t(title)}</strong><p>{t(detail)}</p></div>
        </div>)}
    </div>
  </section>;
}

export function Footer({ today }: { today: string }) {
  const { t } = useLocale();
  const email = document.querySelector<HTMLMetaElement>('meta[name="contact-email"]')?.content;
  return <footer className="wrap footer">
    <div><b>kuruma.</b> / tutor · {today.slice(0, 4)}</div>
    {email && <a className="footer-link" href={'mailto:' + email}>{t('contacts')}</a>}
    <div>Europe/Oslo · UTC+1 / UTC+2</div>
  </footer>;
}
