import { MessageCircle, Send, X } from 'lucide-react';
import { useLocale } from './ui';

const telegramUsername = 'Kuruma31';
export const telegramHandle = '@' + telegramUsername;
export const telegramURL = 'https://t.me/' + telegramUsername;

export function ContactBubble() {
  const { t } = useLocale();
  return <>
    <button type="button" className="btn accent telegram-help-trigger" popoverTarget="telegram-help"
      aria-label={t('contactQuestion')} title={t('contactQuestion')}>
      <MessageCircle size={22} aria-hidden="true"/><span>{t('contactQuestion')}</span>
    </button>
    <section id="telegram-help" className="telegram-help-panel" popover="auto" aria-labelledby="telegram-help-title">
      <h2 id="telegram-help-title">{t('contactQuestion')}</h2>
      <p>{t('contactQuestionHelp')}</p>
      <a className="btn accent telegram-help-link" href={telegramURL} target="_blank" rel="noopener noreferrer">
        <Send size={18} aria-hidden="true"/>
        <span>{t('contactTelegram')}<small>{telegramHandle}</small></span>
      </a>
      <button type="button" className="xbtn telegram-help-close" popoverTarget="telegram-help" popoverTargetAction="hide"
        aria-label={t('close')}><X size={18} aria-hidden="true"/></button>
    </section>
  </>;
}
