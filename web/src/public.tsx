import { useCallback, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { type Attempt, BookingDialog, type DayTime } from './booking-dialog';
import { type Day, Heatmap, Slots } from './calendar';
import { monday, osloDate, shift } from './dates';
import { json, message } from './http';
import { langText } from './i18n';
import { Footer, Header, Overview, Steps } from './landing';
import { LanguageProvider, Modal, useLocale } from './ui';
import './common.css';
import './public.css';

const compactQuery = '(max-width: 800px)';
type Clock = { now: string; environment: string };
function App() {
  const { lang } = useLocale();
  const [today, setToday] = useState(() => osloDate(new Date()));
  const [clockReady, setClockReady] = useState(false);
  const [compact, setCompact] = useState(() => matchMedia(compactQuery).matches);
  const [sheet, setSheet] = useState(false);
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState('');
  const [time, setTime] = useState('');
  const [booking, setBooking] = useState<DayTime>();
  const [data, setData] = useState<{ start: string; days: Day[] }>();
  const [problem, setProblem] = useState<unknown>();
  const [busy, setBusy] = useState(true);
  const [revision, setRevision] = useState(0);
  const attempt = useRef<Attempt | null>(null);
  const start = shift(monday(today), offset * 7);
  const days = data?.start === start ? data.days : [];
  const defaultDay = compact ? undefined : days.find(({ status }) => status === 'free' || status === 'partial');
  const day = days.find(({ date }) => date === selected) ?? defaultDay;
  const refresh = useCallback(() => setRevision((r) => r + 1), []);

  useEffect(() => { document.title = 'KURUMA Tutor — ' + langText(lang, 'hero'); }, [lang]);
  useEffect(() => {
    const query = matchMedia(compactQuery);
    function resize() { setCompact(query.matches); if (!query.matches) setSheet(false); }
    query.addEventListener('change', resize);
    return () => query.removeEventListener('change', resize);
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    let fixed = false;
    let difference = 0;
    void json<Clock>('/api/v1/health', { signal: controller.signal }).then(({ now, environment }) => {
      const serverTime = new Date(now);
      setToday(osloDate(serverTime));
      fixed = environment === 'benchmark';
      difference = serverTime.getTime() - Date.now();
    }).catch(() => undefined).finally(() => { if (!controller.signal.aborted) setClockReady(true); });
    function update() {
      if (!fixed) setToday(osloDate(new Date(Date.now() + difference)));
      if (document.visibilityState === 'visible') refresh();
    }
    const timer = window.setInterval(update, 60000);
    window.addEventListener('focus', update);
    return () => { controller.abort(); window.clearInterval(timer); window.removeEventListener('focus', update); };
  }, [refresh]);
  useEffect(() => {
    if (!clockReady) return;
    const controller = new AbortController();
    setBusy(true);
    setProblem(undefined);
    void json<{ days: Day[] }>('/api/v1/availability?' + new URLSearchParams({ from: start, to: shift(start, 181) }), { signal: controller.signal })
      .then((result) => setData({ start, days: result.days }))
      .catch((error) => { if (!controller.signal.aborted) setProblem(error); })
      .finally(() => { if (!controller.signal.aborted) setBusy(false); });
    return () => controller.abort();
  }, [start, revision, clockReady]);
  function move(delta: number) {
    setOffset((value) => Math.max(0, Math.min(26, value + delta)));
    setSelected(''); setTime(''); setProblem(undefined); setBusy(true);
  }
  function openBooking() {
    if (day && time) { setSheet(false); setBooking({ date: day.date, time }); }
  }
  const slots = { day, selectedTime: time, onSelect: setTime, onBook: openBooking };
  return <>
    <Header/>
    <main className="wrap page">
      <Overview count={days.length ? days.filter(({ status }) => status === 'free' || status === 'partial').length : undefined}/>
      <div className="main-grid" id="book">
        <Heatmap start={start} today={today} days={days} offset={offset} selected={day?.date ?? ''} busy={busy}
          error={problem === undefined ? '' : message(problem, lang)} onOffset={move}
          onSelect={(date) => { setSelected(date); setTime(''); if (compact) setSheet(true); }} onRetry={refresh}/>
        {!compact && <aside className="panel" aria-labelledby="time-title"><Slots {...slots}/></aside>}
      </div>
      <Steps/>
    </main>
    <Footer today={today}/>
    {compact && sheet && <Modal sheet labelledBy="time-title" restoreId={'date-' + selected} onClose={() => setSheet(false)}>
      <Slots {...slots} onClose={() => setSheet(false)}/>
    </Modal>}
    {booking && <BookingDialog slot={booking} attempt={attempt} onClose={() => setBooking(undefined)} onRefresh={refresh}
      restoreId={compact ? 'date-' + booking.date : 'chosen-date'}/>}
  </>;
}

createRoot(document.getElementById('root')!).render(<LanguageProvider><App/></LanguageProvider>);
