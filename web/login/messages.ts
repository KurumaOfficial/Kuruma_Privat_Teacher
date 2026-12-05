import type { Lang } from '../src/i18n';

const copy = {
  loginTitle: ['Вхід власника', 'Вход владельца', 'Tutor sign-in', 'Innlogging for lærer'],
  loginDescription: ['Введіть пароль для доступу до розкладу та записів.', 'Введите пароль для доступа к расписанию и записям.', 'Enter your password to access the schedule and bookings.', 'Skriv inn passordet for å åpne timeplanen og bestillingene.'],
  login: ['Увійти', 'Войти', 'Sign in', 'Logg inn'],
  checking: ['Перевіряємо доступ…', 'Проверяем доступ…', 'Signing in…', 'Logger inn…'],
  password: ['Пароль', 'Пароль', 'Password', 'Passord'],
  passwordWrong: ['Неправильний пароль.', 'Неверный пароль.', 'Incorrect password.', 'Feil passord.'],
} as const;
export type LoginKey = keyof typeof copy;
const index = { uk: 0, ru: 1, en: 2, nb: 3 } as const satisfies Record<Lang, number>;
export const loginText = (lang: Lang, key: LoginKey) => copy[key][index[lang]];
