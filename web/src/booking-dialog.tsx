import { useEffect, useRef, useState, type FormEvent, type RefObject } from 'react';
import { labelDate } from './dates';
import { APIError, json, message } from './http';
import { lessonPrice } from './i18n';
import { Feedback, Modal, useLocale } from './ui';

export type DayTime = { date: string; time: string };
type Mode = 'online' | 'inperson';
type Confirmation = {
  booking: DayTime & { id: string; status: 'confirmed'; startAt: string; endAt: string };
  calendarUrl: string;
  emailStatus: 'pending' | 'sent' | 'failed' | 'disabled';
};
type Draft = DayTime & { name: string; phone: string; mode: Mode; email: string; topic: string; note: string };
export type Attempt = { key: string; data: Draft };
const mapURL = 'https://maps.app.goo.gl/Uo837bdpJbj539wZ8';
const mapEmbed = 'https://www.google.com/maps?q=59.981369%2C12.120114&z=15&output=embed';

function normalizePhone(value: string) {
  const compact = value.trim().replace(/[\s().-]/gu, '');
  if (compact.startsWith('00')) return '+' + compact.slice(2);
  if (/^[0-9]{8}$/u.test(compact)) return '+47' + compact;
  return compact;
}

export function BookingDialog({ slot, onClose, onRefresh, attempt, restoreId }: {
  slot: DayTime; onClose: () => void; onRefresh: () => void; attempt: RefObject<Attempt | null>; restoreId: string;
}) {
  const { lang, t } = useLocale();
  const [result, setResult] = useState<Confirmation>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [validation, setValidation] = useState<'phoneError' | 'nameError'>();
  const [conflict, setConflict] = useState(false);
  const title = useRef<HTMLHeadingElement>(null);
  const name = useRef<HTMLInputElement>(null);
  const phone = useRef<HTMLInputElement>(null);
  const previous = attempt.current?.data;
  const draft = previous?.date === slot.date && previous.time === slot.time ? previous : undefined;
  const [form, setForm] = useState(() => ({ name: draft?.name ?? '', phone: draft?.phone ?? '', email: draft?.email ?? '', topic: draft?.topic ?? '', note: draft?.note ?? '', mode: draft?.mode ?? 'online' as Mode }));
  const displayDate = labelDate(slot.date, 'long', lang) + ' · ' + slot.time + ' · Europe/Oslo';
  const update = (key: keyof typeof form, value: string) => setForm((input) => ({ ...input, [key]: value }));

  useEffect(() => { if (result) title.current?.focus(); else name.current?.focus(); }, [result]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || conflict) return;
    const data: Draft = {
      ...slot, mode: form.mode, phone: normalizePhone(form.phone), name: form.name.trim(),
      email: form.email.trim(), topic: form.topic.trim(), note: form.note.trim(),
    };
    setValidation(undefined);
    setProblem(undefined);
    if (Array.from(data.name).length < 2) { setValidation('nameError'); name.current?.focus(); return; }
    if (!/^\+[1-9][0-9]{6,14}$/u.test(data.phone)) { setValidation('phoneError'); phone.current?.focus(); return; }
    if (JSON.stringify(attempt.current?.data) !== JSON.stringify(data)) attempt.current = { data, key: crypto.randomUUID() };
    setBusy(true);
    try {
      const confirmation = await json<Confirmation>('/api/v1/bookings', {
        method: 'POST', body: data, headers: { 'Idempotency-Key': attempt.current!.key },
      });
      attempt.current = null;
      setResult(confirmation);
      onRefresh();
    } catch (error) {
      if (error instanceof APIError && error.code === 'slot_conflict') {
        attempt.current = null;
        setConflict(true);
        onRefresh();
      }
      setProblem(error);
    } finally { setBusy(false); }
  }
  const closeButton = <button type="button" className="xbtn" aria-label={t('close')} disabled={busy} onClick={onClose}>×</button>;
  return <Modal busy={busy} onClose={onClose} restoreId={restoreId}>
    {result ? <div className="success">
      <div className="dlg-head"><div><div className="eyebrow">{t('done')}</div><h2 id="dlg-title" ref={title} tabIndex={-1}>{t('created')}</h2></div>{closeButton}</div>
      <div className="dlg-body">
        <div className="ok-mark" aria-hidden="true">✓</div><p>{t(result.emailStatus)}</p>
        <div className="ticket"><b>{displayDate}</b><span>{normalizePhone(form.phone)}</span><span>{t(form.mode)}</span>
          <span>{t('cost') + ' · ' + lessonPrice + ' / ' + t('durationValue')}</span>
          {form.mode === 'inperson' && <a className="success-location" href={mapURL} target="_blank" rel="noreferrer">{t('openMap')}</a>}
        </div>
        <div className="success-buttons">
          <a href={result.calendarUrl} className="btn accent full" download>{t('calendar')}</a>
          <button type="button" className="btn full" onClick={onClose}>{t('back')}</button>
        </div>
      </div>
    </div> : <>
      <div className="dlg-head"><div><div className="eyebrow">{t('confirmation')}</div><h2 id="dlg-title">{t('bookingTitle')}</h2><p>{t('bookingDesc')}</p></div>{closeButton}</div>
      <div className="dlg-body">
        <div className="ticket"><span>{displayDate}</span><strong>{t('durationValue')}</strong></div>
        <div className="price-summary"><span>{t('priceLabel')}</span><strong>{lessonPrice}</strong></div>
        <form onSubmit={submit}>
          <fieldset className="lesson-mode" disabled={busy}><legend>{t('format')}</legend>
            <div className="mode-grid">
              {(['online', 'inperson'] as const).map((mode) => <label key={mode} className="mode-option">
                <input type="radio" name="lesson-mode" value={mode} checked={form.mode === mode} onChange={() => setForm((state) => ({ ...state, mode }))}/>
                <span className="mode-content"><span className="mode-symbol" aria-hidden="true">{mode === 'online' ? '◈' : '⌖'}</span>
                  <strong>{t(mode)}</strong><small>{t(mode === 'online' ? 'onlineHelp' : 'inpersonHelp')}</small></span>
              </label>)}
            </div>
          </fieldset>
          {form.mode === 'inperson' && <div className="location-preview">
            <div className="location-details"><div><strong>{t('meeting')}</strong><span>59.981369, 12.120114 · Norway</span></div>
              <a href={mapURL} target="_blank" rel="noreferrer">{t('openMap')}</a></div>
            <iframe title={t('mapTitle')} src={mapEmbed} loading="lazy" referrerPolicy="no-referrer"/>
            <p className="map-caption">{t('mapCaption')}</p>
          </div>}
          <div className="field"><label htmlFor="student-name">{t('name')}</label>
            <input ref={name} className="field-input" id="student-name" autoComplete="name" maxLength={160} required disabled={busy}
              value={form.name} onChange={(event) => update('name', event.target.value)} placeholder={t('namePlaceholder')}/></div>
          <div className="field"><label htmlFor="student-phone">{t('phone')}</label>
            <input ref={phone} className="field-input" id="student-phone" type="tel" inputMode="tel" autoComplete="tel" maxLength={32} required disabled={busy}
              value={form.phone} onChange={(event) => update('phone', event.target.value)} placeholder="+47"/></div>
          <div className="field"><label htmlFor="student-topic">{t('topic')}</label>
            <input className="field-input" id="student-topic" maxLength={240} disabled={busy}
              value={form.topic} onChange={(event) => update('topic', event.target.value)} placeholder={t('topicPlaceholder')}/></div>
          <div className="field"><label htmlFor="student-note">{t('note')}</label>
            <textarea className="field-input" id="student-note" maxLength={1200} disabled={busy}
              value={form.note} onChange={(event) => update('note', event.target.value)} placeholder={t('notePlaceholder')}/></div>
          <details className="extra-fields"><summary>{t('email')}</summary>
            <div className="field"><label htmlFor="student-email">Email</label>
              <input className="field-input" id="student-email" type="email" autoComplete="email" maxLength={180}
                value={form.email} onChange={(event) => update('email', event.target.value)} disabled={busy}/></div></details>
          {validation && <Feedback error>{t(validation)}</Feedback>}
          {problem !== undefined && <Feedback error>{message(problem, lang)}</Feedback>}
          {conflict ? <button type="button" className="btn full" onClick={onClose}>{t('back')}</button>
            : <button className="btn accent full" type="submit" disabled={busy}>{t(busy ? 'confirming' : 'confirm')}</button>}
          <p className="dialog-note">{t('privacy')}</p>
        </form>
      </div>
    </>}
  </Modal>;
}
