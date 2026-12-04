import { test, expect, type Page } from '@playwright/test';
import { join } from 'node:path';

const password = process.env.KT_TEST_PASSWORD ?? 'isolated-e2e-password';
const screenshotDir = process.env.KT_SCREENSHOTS_DIR;
async function openBooking(page: Page, time = '17:30') {
  await page.goto('/');
  await page.getByRole('button', { name: 'РУС' }).click();
  if ((page.viewportSize()?.width ?? 1280) <= 800) await page.locator('button[data-date="2027-03-26"]').click();
  await page.locator('button.slot', { hasText: new RegExp('^' + time + '$') }).click();
  await page.getByRole('button', { name: 'Записаться · ' + time }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
}
async function enterBooking(page: Page, name: string) {
  await page.getByLabel('Ваше имя *').fill(name);
  await page.getByLabel('Номер телефона *').fill('+47 400 12 345');
}
async function login(page: Page) {
  await page.goto('/admin');
  await expect(page.getByRole('heading', { name: 'Вход владельца' })).toBeVisible();
  await page.getByLabel('Пароль').fill(password);
  await page.getByRole('button', { name: 'Войти' }).click();
  await expect(page.getByRole('heading', { name: 'Управление занятиями' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Недельное расписание' })).toBeVisible();
}
for (const [width, height] of [[1440, 900], [768, 1024], [390, 844], [320, 740]]) {
  test('responsive calendar and no private requests at ' + width + ' px', async ({ page }) => {
    const problems: string[] = [];
    const privateRequests: string[] = [];
    page.on('pageerror', (error) => problems.push(error.message));
    page.on('console', (entry) => { if (entry.type() === 'error') problems.push(entry.text() + ' · ' + entry.location().url); });
    page.on('request', (request) => { if (new URL(request.url()).pathname.includes('admin')) privateRequests.push(request.url()); });
    await page.setViewportSize({ width, height });
    await page.goto('/');
    await expect(page.getByRole('heading', { name: 'Знайдіть зручний час для заняття' })).toBeVisible();
    const header = page.getByRole('banner');
    const logo = header.locator('.brand-logo');
    await expect(logo).toHaveAttribute('src', '/brand/kuruma-logo.svg');
    await expect.poll(() => logo.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
    await expect(header.getByText('Персональні заняття')).toBeVisible();
    await expect(header.getByRole('link', { name: 'Записатися' })).toHaveCount(0);
    await expect(page.locator('button[data-date="2027-03-26"]')).toBeEnabled();
    await expect(page.locator('.cell')).toHaveCount(182);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(privateRequests).toEqual([]);
    expect(problems).toEqual([]);
    if (screenshotDir && (width === 1440 || width === 390)) {
      await page.screenshot({ path: join(screenshotDir, 'kuruma-' + width + '.png'), fullPage: true });
    }
    await page.getByRole('button', { name: 'РУС' }).click();
    await expect(page.getByRole('heading', { name: 'Найдите удобное время для занятия' })).toBeVisible();
    const day = page.locator('button[data-date="2027-03-26"]');
    await day.focus();
    await page.keyboard.press('ArrowDown');
    await expect(page.locator('button[data-date="2027-03-27"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.locator('#chosen-date')).toHaveText('27 марта');
    if (width <= 800) {
      await expect(page.getByRole('dialog', { name: 'Выбор времени' })).toBeVisible();
      if (screenshotDir && width === 390) {
        await page.screenshot({ path: join(screenshotDir, 'kuruma-mobile-time.png') });
      }
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
    }
    for (let i = 0; i < 7; i++) await page.getByRole('button', { name: 'Следующие 4 недели' }).click();
    await expect(page.getByRole('button', { name: 'Следующие 4 недели' })).toBeDisabled();
    await page.getByRole('button', { name: 'Предыдущие 4 недели' }).click();
    await expect(page.getByRole('button', { name: 'Следующие 4 недели' })).toBeEnabled();
  });
}

test('live booking, focus, calendar export, protected admin, weekly, blocking, CSV and cancel', async ({ page, browser }) => {
  await openBooking(page);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Записаться · 17:30' })).toBeFocused();
  await page.getByRole('button', { name: 'Записаться · 17:30' }).click();
  await expect(page.getByLabel('Ваше имя *')).toBeFocused();
  await expect(page.getByLabel('Тема занятия (необязательно)')).toHaveCount(0);
  await enterBooking(page, 'Ученик QA');
  await page.getByText('Электронная почта для подтверждения (необязательно)').click();
  await page.getByLabel('Email', { exact: true }).fill('student@example.test');
  await page.getByRole('button', { name: 'Подтвердить запись' }).click();
  await expect(page.getByRole('heading', { name: 'Запись создана' })).toBeFocused();
  const calendar = page.getByRole('link', { name: 'Добавить в календарь (.ics)' });
  const exportResponse = await page.request.get((await calendar.getAttribute('href'))!);
  expect(exportResponse.headers()['content-type']).toContain('text/calendar');
  expect(await exportResponse.text()).toContain('DTSTART:20270326T163000Z');
  await page.getByRole('button', { name: 'Вернуться к расписанию' }).click();
  await expect(page.locator('button.slot', { hasText: '17:30' })).toBeDisabled();
  await login(page);
  const privateSource = await page.locator('script[type=module]').getAttribute('src');
  expect(privateSource).toMatch(/^\/admin\/assets\/files\//);
  const anon = await browser.newContext({ baseURL: new URL(page.url()).origin });
  expect((await anon.request.get(privateSource!)).status()).toBe(404);
  const anonHtml = await (await anon.request.get('/admin')).text();
  expect(anonHtml).not.toContain(privateSource);
  expect((await anon.request.get('/api/v1/admin/bookings')).status()).toBe(401);
  await anon.close();

  await page.getByRole('searchbox').fill('40012345');
  await expect(page.getByText('Ученик QA')).toBeVisible();
  await expect(page.getByText('+4740012345')).toBeVisible();
  await expect(page.getByText('Онлайн', { exact: true })).toBeVisible();
  for (const width of [390, 320, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'kuruma-admin.png'), fullPage: true });
  const csv = await page.request.get('/api/v1/admin/bookings.csv?include=contact');
  expect(await csv.text()).toContain('Ученик QA');
  expect(await csv.text()).toContain("'+4740012345,online");
  await page.getByRole('button', { name: 'Отменить запись Ученик QA' }).click();
  await page.getByRole('button', { name: 'Подтвердить отмену' }).click();
  await expect(page.getByText('Запись отменена.')).toBeVisible();

  await page.locator('#block-date').fill('2027-03-27');
  await page.getByLabel('Причина (необязательно)').fill('Выходной QA');
  await page.getByRole('button', { name: 'Закрыть выбранный день' }).click();
  await expect(page.getByText('Выходной QA')).toBeVisible();
  await page.getByRole('button', { name: /Открыть дату 27 марта/ }).click();
  await expect(page.getByText('Выходной QA')).toHaveCount(0);

  const friday = page.getByLabel('Пятница', { exact: true }).and(page.locator('input'));
  await friday.fill('25:00');
  await page.getByRole('button', { name: 'Сохранить график' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await friday.fill('20:30, 17:30, 17:30');
  await page.getByRole('button', { name: 'Сохранить график' }).click();
  await expect(friday).toHaveValue('17:30, 20:30');
  await page.getByRole('button', { name: 'Сбросить демо' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Сбросить демо' }).click();
  await expect(page.getByLabel('Пятница', { exact: true }).and(page.locator('input'))).toHaveValue('16:00, 17:30, 19:00');
  await page.getByRole('button', { name: 'Выйти' }).click();
  await expect(page.getByRole('heading', { name: 'Вход владельца' })).toBeVisible();
  expect((await page.request.get(privateSource!)).status()).toBe(404);
});

test('booking network retry reuses the request key and handles a stale slot', async ({ page, request }) => {
  await openBooking(page, '19:00');
  await enterBooking(page, 'QA Network');
  const keys: string[] = [];
  const routePattern = '**/api/v1/bookings';
  await page.route(routePattern, async (route) => {
    keys.push(route.request().headers()['idempotency-key']!);
    if (keys.length === 1) await route.abort('failed');
    else await route.continue();
  });
  await page.getByRole('button', { name: 'Подтвердить запись' }).click();
  await expect(page.getByRole('alert')).toContainText('Не удалось связаться');
  const made = await request.post('/api/v1/bookings', {
    headers: { 'Idempotency-Key': 'e2e-independent-booking' },
    data: { date: '2027-03-26', time: '19:00', name: 'Другая запись', email: 'other-qa@example.com' },
  });
  expect(made.status()).toBe(201);
  await page.getByRole('button', { name: 'Подтвердить запись' }).click();
  await expect(page.getByRole('alert')).toContainText('время больше недоступно');
  expect(keys).toHaveLength(2);
  expect(keys[0]).toBe(keys[1]);
});

test('hybrid lesson shows the map only after selecting in person', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route('https://www.google.com/maps?**', (route) => route.fulfill({ body: 'Local map placeholder' }));
  await openBooking(page, '17:30');
  await expect(page.locator('iframe')).toHaveCount(0);
  await page.getByText('Встреча на месте').click();
  await expect(page.getByRole('link', { name: 'Открыть в Google Maps' })).toHaveAttribute('href', 'https://maps.app.goo.gl/Uo837bdpJbj539wZ8');
  await expect(page.locator('iframe')).toHaveAttribute('src', /59\.981369%2C12\.120114/);
  await page.getByText('Видеосвязь').click();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page.getByText('250 kr')).toHaveCount(2);
});
