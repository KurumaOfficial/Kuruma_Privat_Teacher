import { CalendarDays, ClipboardCheck, Clock, Tag } from 'lucide-react';
import { Brand, LanguagePicker, ThemePicker, useLocale } from './ui';
import { lessonPrice } from './i18n';
import { WinterDecor } from './season';

export function Header({ winter }: { winter: boolean }) {
  return <header className="top"><div className="wrap top-inner">
    <Brand winter={winter}/>
    <div className="top-tools"><ThemePicker/><LanguagePicker/></div>
  </div></header>;
}

export function AboutLessons({ winter }: { winter: boolean }) {
  const { t } = useLocale();
  return <section className={'overview lesson-intro' + (winter ? ' has-winter-decor' : '')} aria-labelledby="lesson-intro-title">
    {winter && <WinterDecor/>}
    <div>
      <h1 id="lesson-intro-title">{t('aboutTitle')}</h1>
      <p>{t('aboutDescription')}</p>
      <div className="hero-price"><Tag className="price-mark" size={16} aria-hidden="true"/><strong>{lessonPrice}</strong>
        <span>{t('perLesson')}</span><span className="price-divider" aria-hidden="true"/><span>{t('bothModes')}</span></div>
    </div>
    <ol className="lesson-facts" role="list">
      {([
        ['aboutAge', 'aboutAgeDetail'],
        ['aboutIndividual', 'aboutIndividualDetail'],
        ['aboutLaptop', 'aboutLaptopDetail'],
      ] as const).map(([title, detail], index) => <li key={title}>
        <span className="lesson-fact-number" aria-hidden="true">{index + 1}</span>
        <div><strong>{t(title)}</strong><p>{t(detail)}</p></div>
      </li>)}
    </ol>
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
  return <footer className="wrap footer public-footer">
    <div><b>kuruma.</b> / tutor · {today.slice(0, 4)}</div>
    {email && <a className="footer-link" href={'mailto:' + email}>{t('contacts')}</a>}
    <div>Europe/Oslo · UTC+1 / UTC+2</div>
  </footer>;
}
