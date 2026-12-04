import type { Lang } from '../src/i18n';

const copy = {
  loginTitle: ['Вхід власника', 'Вход владельца'],
  loginDescription: ['Введіть пароль для доступу до розкладу та записів.', 'Введите пароль для доступа к расписанию и записям.'],
  login: ['Увійти', 'Войти'],
  checking: ['Перевіряємо доступ…', 'Проверяем доступ…'],
  password: ['Пароль', 'Пароль'],
  passwordWrong: ['Неправильний пароль.', 'Неверный пароль.'],
} as const;
export type LoginKey = keyof typeof copy;
export const loginText = (lang: Lang, key: LoginKey) => copy[key][lang === 'uk' ? 0 : 1];
