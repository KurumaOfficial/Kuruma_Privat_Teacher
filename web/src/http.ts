import { langText, type Lang, type TextKey } from './i18n';

export class APIError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) {
    super(message);
  }
}

type Options = Omit<RequestInit, 'body'> & { body?: object };

export async function json<T>(url: string, options: Options = {}): Promise<T> {
  const { body, signal, headers, ...init } = options;
  const requestHeaders = new Headers(headers);
  requestHeaders.set('Accept', 'application/json');
  if (body !== undefined) requestHeaders.set('Content-Type', 'application/json');
  const timeout = AbortSignal.timeout(21000);
  let response: Response;
  try {
    response = await fetch(url, {
      ...init, credentials: 'same-origin', cache: 'no-store',
      signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
      headers: requestHeaders, body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new APIError(0, 'network_error', 'Не удалось связаться с сервисом. Повторите попытку.');
  }
  if (response.status === 204) return undefined as T;
  const payload = await response.json().catch(() => null);
  if (!response.ok || payload === null) {
    throw new APIError(response.status, payload?.error?.code ?? 'server_error',
      payload?.error?.message ?? 'Сервис временно недоступен. Повторите попытку.');
  }
  return payload as T;
}

export function message(error: unknown, lang: Lang) {
  if (error instanceof APIError) {
    if (lang === 'ru') return error.message;
    const known: Record<string, TextKey> = {
      slot_conflict: 'conflict', network_error: 'network', rate_limit: 'slowDown', invalid_request: 'invalid',
    };
    return langText(lang, known[error.code] ?? 'backend');
  }
  return langText(lang, 'backend');
}
