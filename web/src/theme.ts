export const themeOptions = ['auto', 'light', 'dark'] as const;
export type ThemePreference = typeof themeOptions[number];

const storageKey = 'kuruma-tutor-theme';
const browserDark = matchMedia('(prefers-color-scheme: dark)');
const osloHour = new Intl.DateTimeFormat('en-GB', { timeZone: 'Europe/Oslo', hour: 'numeric', hourCycle: 'h23' });
const subscribers = new Set<() => void>();

function readTheme(): ThemePreference {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored === 'light' || stored === 'dark') return stored;
  } catch { /* the theme remains available until the page is closed */ }
  return 'auto';
}

let preference = readTheme();
export const getTheme = () => preference;
export function subscribeTheme(fn: () => void) {
  subscribers.add(fn);
  return () => { subscribers.delete(fn); };
}

function applyTheme() {
  const hour = Number(osloHour.format(new Date()));
  const resolved = preference === 'auto'
    ? (browserDark.matches || hour >= 23 || hour < 6 ? 'dark' : 'light')
    : preference;
  document.documentElement.dataset.theme = resolved;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', resolved === 'dark' ? '#111620' : '#f7f9fc');
}

function updateTheme(value: ThemePreference) {
  preference = value;
  applyTheme();
  subscribers.forEach((fn) => fn());
}

export function setTheme(value: ThemePreference) {
  try { localStorage.setItem(storageKey, value); } catch { /* continue with the in-memory theme */ }
  updateTheme(value);
}

applyTheme();
browserDark.addEventListener('change', applyTheme);
window.addEventListener('focus', applyTheme);
window.addEventListener('storage', (event) => {
  if (event.key === storageKey || event.key === null) updateTheme(readTheme());
});
function refreshAtMinute() {
  window.setTimeout(() => {
    applyTheme();
    refreshAtMinute();
  }, 60_000 - Date.now() % 60_000);
}
refreshAtMinute();
