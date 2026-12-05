import type { Lang } from './i18n';

const oslo = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Europe/Oslo', year: 'numeric', month: '2-digit', day: '2-digit',
});
export const dayNames = {
  uk: ['Неділя', 'Понеділок', 'Вівторок', 'Середа', 'Четвер', 'П’ятниця', 'Субота'],
  ru: ['Воскресенье', 'Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота'],
  en: ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'],
  nb: ['Søndag', 'Mandag', 'Tirsdag', 'Onsdag', 'Torsdag', 'Fredag', 'Lørdag'],
};
export const dayAxis = {
  uk: ['Пн', '', 'Ср', '', 'Пт', '', 'Нд'],
  ru: ['Пн', '', 'Ср', '', 'Пт', '', 'Вс'],
  en: ['Mon', '', 'Wed', '', 'Fri', '', 'Sun'],
  nb: ['Man', '', 'Ons', '', 'Fre', '', 'Søn'],
} satisfies Record<Lang, string[]>;
export const osloDate = (now: Date) => oslo.format(now);
export const asDate = (date: string) => new Date(date + 'T12:00:00Z');
export const weekday = (date: string) => asDate(date).getUTCDay();
export const shift = (date: string, by: number) => {
  const value = asDate(date);
  value.setUTCDate(value.getUTCDate() + by);
  return value.toISOString().slice(0, 10);
};
export const monday = (date: string) => shift(date, -((weekday(date) + 6) % 7));
function dateFormatters(locale: string) {
  return {
    short: new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', timeZone: 'UTC' }),
    long: new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }),
    period: new Intl.DateTimeFormat(locale, { month: 'short', year: 'numeric', timeZone: 'UTC' }),
    month: new Intl.DateTimeFormat(locale, { month: 'short', timeZone: 'UTC' }),
  };
}
const formatters = {
  uk: dateFormatters('uk-UA'), ru: dateFormatters('ru-RU'),
  en: dateFormatters('en-GB'), nb: dateFormatters('nb-NO'),
} satisfies Record<Lang, ReturnType<typeof dateFormatters>>;
export const labelDate = (date: string, style: keyof ReturnType<typeof dateFormatters> = 'short', lang: Lang = 'uk') =>
  formatters[lang][style].format(asDate(date));
