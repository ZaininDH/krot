// Единая точка обращения к API: сессия cookie, CSRF на изменениях,
// X-Request-Id показывается при ошибке (spec §9).

export type Session = { login: string; role: string };

export class ApiError extends Error {
  code: string;
  request_id: string;
  status: number;
  retry_after: number;

  constructor(code: string, message: string, request_id: string, status: number, retry_after: number) {
    super(message);
    this.code = code;
    this.request_id = request_id;
    this.status = status;
    this.retry_after = retry_after;
  }
}

export function csrfToken(): string {
  const m = document.cookie.match(/(?:^|;\s*)krot_csrf=([^;]+)/);
  return m ? decodeURIComponent(m[1]) : "";
}

export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET") headers["X-CSRF-Token"] = csrfToken();
  const res = await fetch("/api/v1" + path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
  });
  const text = await res.text();
  let data: any = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  if (!res.ok) {
    const e = data && data.error ? data.error : {};
    throw new ApiError(
      e.code ?? "internal",
      e.message ?? (text || res.statusText),
      e.request_id ?? res.headers.get("X-Request-Id") ?? "",
      res.status,
      Number(res.headers.get("Retry-After") ?? e.retry_after ?? 0),
    );
  }
  return data as T;
}

export function fmtSize(mb: number): string {
  if (!mb) return "—";
  if (mb >= 1024) {
    const gb = mb / 1024;
    return (gb >= 100 ? Math.round(gb) : Math.round(gb * 10) / 10).toString() + " ГБ";
  }
  return mb + " МБ";
}

// RFC3339 сервер пишет в UTC с миллисекундами; в tables это шум. Компактно:
// «2026-12-03 00:09:18» в местном времени.
export function fmtStamp(s: string): string {
  if (!s) return "—";
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()) +
    " " + pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds())
  );
}

export function fmtTime(s: string): string {
  if (!s) return "—";
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const pad = (n: number) => String(n).padStart(2, "0");
  return pad(d.getHours()) + ":" + pad(d.getMinutes()) + " " + pad(d.getDate()) + "." + pad(d.getMonth() + 1);
}

export function ago(s: string): string {
  if (!s) return "нет данных";
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const min = Math.round((Date.now() - d.getTime()) / 60000);
  if (min < 1) return "сейчас";
  if (min < 60) return min + " мин назад";
  const h = Math.round(min / 60);
  if (h < 48) return h + " ч назад";
  return Math.round(h / 24) + " сут назад";
}
