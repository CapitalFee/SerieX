// HTTP client for the SerieX Tax server (same request and error rules as the SerieX Books and
// SerieX Payroll clients, so the three apps behave alike).
//
// Household calls use paths relative to /api/h/{householdId} of the open household (e.g.
// api.get('/years'), api.put('/y/2026/sections/profile', body)). api.for(id) does the same for any
// household (the start screen acts on households that are not open). Global calls use api.global.*
// with paths relative to /api (e.g. api.global.get('/households')).
//
// Server questions are handled here so every screen gets them for free:
//   code "confirm" -> Yes/No box; on Yes the request is re-sent with ?force=1
// The message boxes themselves are provided by the UI through setPromptHandlers(). SerieX Tax has
// no sign-in and no closing date, so there are no login or password questions.
//
// Every request that changes data of the open household is reported to the write observers
// (observeWrites), which feed the "All saved" state of the footer.

export class ApiError extends Error {
  status: number;
  code: string;
  field?: string;
  constructor(status: number, code: string, message: string, field?: string) {
    super(message);
    this.status = status;
    this.code = code;
    this.field = field;
  }
}

export interface PromptHandlers {
  confirm(message: string, title?: string): Promise<boolean>;
  /** Part of the shared UI kit's handlers; SerieX Tax never asks for a password. */
  password(message: string, title?: string): Promise<string | null>;
}

let householdId: string | null = null;
let prompts: PromptHandlers = {
  confirm: async (m) => window.confirm(m),
  password: async (m) => window.prompt(m),
};

/** Sets the open household: household calls go to /api/h/{id}/... */
export function setHouseholdId(id: string | null) {
  householdId = id;
}
export function getHouseholdId(): string | null {
  return householdId;
}
export function setPromptHandlers(h: PromptHandlers) {
  prompts = h;
}

/** A finished or started request that changes data (POST, PUT, PATCH, DELETE). */
export interface WriteEvent {
  phase: 'start' | 'end';
  method: string;
  /** Full address of the request (/api/...). */
  url: string;
  /** Household the request changes, when it changes one ('' for other requests). */
  household: string;
  /** Set on 'end': the error when the request failed (cancelled requests are not errors). */
  error?: ApiError;
}

const writeObservers = new Set<(e: WriteEvent) => void>();

/** Calls fn for every request that changes data; returns an unsubscribe function. */
export function observeWrites(fn: (e: WriteEvent) => void): () => void {
  writeObservers.add(fn);
  return () => writeObservers.delete(fn);
}

/** Household a request address belongs to: /api/h/{id}/... or /api/households/{id}[/...]. */
function householdOf(url: string): string {
  const m = /^\/api\/(?:h|households)\/([^/?]+)/.exec(url);
  if (!m || m[1] === 'restore') return '';
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return '';
  }
}

export interface RequestOptions {
  /** Path is relative to /api instead of /api/h/{householdId}. */
  global?: boolean;
  /** Household the path is relative to (instead of the open one). */
  household?: string;
  /** Pre-confirm questions (adds ?force=1). */
  force?: boolean;
  /** Extra request headers. */
  headers?: Record<string, string>;
  /** Return the raw Response (downloads). */
  raw?: boolean;
  /** Do not show question boxes; throw instead. */
  noPrompt?: boolean;
  signal?: AbortSignal;
}

function buildUrl(path: string, opts: RequestOptions): string {
  let base: string;
  if (opts.global) {
    base = '/api' + path;
  } else {
    const id = opts.household ?? householdId;
    if (!id) throw new ApiError(0, 'no_household', 'No household is open.');
    base = `/api/h/${encodeURIComponent(id)}` + path;
  }
  if (opts.force) base += (base.includes('?') ? '&' : '?') + 'force=1';
  return base;
}

/** Build a query string from an object, skipping null/undefined/'' values. */
export function qs(params: Record<string, unknown> | undefined): string {
  if (!params) return '';
  const parts: string[] = [];
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue;
    if (Array.isArray(v)) {
      if (v.length) parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(v.join(','))}`);
    } else {
      parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
    }
  }
  return parts.length ? '?' + parts.join('&') : '';
}

/** A request body sent as it is (a file), with its content type. */
class RawBody {
  constructor(
    readonly data: Blob,
    readonly contentType: string,
  ) {}
}

const UNREACHABLE = 'The SerieX Tax server could not be reached. Check that it is running, then try again.';

async function request<T>(method: string, path: string, body?: unknown, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...(opts.headers ?? {}) };
  let payload: BodyInit | undefined;
  if (body instanceof RawBody) {
    headers['Content-Type'] = body.contentType;
    payload = body.data;
  } else if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }

  const url = buildUrl(path, opts);
  const write = method !== 'GET' && method !== 'HEAD';
  const event = write ? { method, url, household: householdOf(url) } : null;
  if (event) writeObservers.forEach((f) => f({ ...event, phase: 'start' }));
  let failure: ApiError | undefined;
  try {
    let res: Response;
    try {
      res = await fetch(url, { method, headers, body: payload, signal: opts.signal });
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') throw e;
      throw new ApiError(0, 'unreachable', UNREACHABLE);
    }
    if (res.ok) {
      if (opts.raw) return res as unknown as T;
      if (res.status === 204) return undefined as T;
      const text = await res.text();
      return (text ? JSON.parse(text) : undefined) as T;
    }

    let err: { error?: string; code?: string; field?: string } | null = null;
    try {
      err = await res.json();
    } catch {
      /* not JSON */
    }
    // The SerieX Tax server always answers JSON; a failure without it came from something in between
    // (for example the development proxy while the server is stopped).
    if (!err && res.status >= 500) throw new ApiError(res.status, 'unreachable', UNREACHABLE);
    err ??= {};
    const e = new ApiError(res.status, err.code ?? 'http_' + res.status, err.error ?? (res.statusText || `The server answered ${res.status}.`), err.field);

    if (!opts.noPrompt && e.code === 'confirm' && !opts.force) {
      const yes = await prompts.confirm(e.message);
      if (yes) return await request<T>(method, path, body, { ...opts, force: true });
      throw new ApiError(e.status, 'cancelled', 'Cancelled.');
    }
    throw e;
  } catch (e) {
    if (e instanceof ApiError && e.code !== 'cancelled') failure = e;
    throw e;
  } finally {
    if (event) writeObservers.forEach((f) => f({ ...event, phase: 'end', error: failure }));
  }
}

/**
 * File name of a download from its Content-Disposition header: the RFC 5987 form
 * (filename*=UTF-8''Ferrante%20household.sxt) is decoded; the plain form (filename="Ferrante.sxt")
 * is used as it is. Falls back to `fallback` when there is none or it cannot be read.
 */
export function downloadFileName(cd: string | null | undefined, fallback: string): string {
  if (!cd) return fallback;
  try {
    const star = /filename\*\s*=\s*([^;]+)/i.exec(cd);
    if (star) {
      let v = star[1].trim().replace(/^"(.*)"$/, '$1');
      const enc = /^([A-Za-z0-9!#$&+.^_`{}~-]*)'[^']*'(.*)$/.exec(v);
      if (enc) v = enc[2];
      try {
        const d = decodeURIComponent(v);
        if (d.trim()) return d;
      } catch {
        /* bad escape: try the plain name */
      }
    }
    const plain = /(?:^|;)\s*filename\s*=\s*(?:"((?:[^"\\]|\\.)*)"|([^;]*))/i.exec(cd);
    if (plain) {
      const v = plain[1] !== undefined ? plain[1].replace(/\\(.)/g, '$1') : (plain[2] ?? '').trim();
      if (v.trim()) return v;
    }
  } catch {
    /* fall back */
  }
  return fallback;
}

/**
 * A file name without the characters a file name can't have on Windows, macOS or Linux (slashes,
 * colons, quotes, angle brackets...): they become spaces. `fallback` when nothing is left.
 */
export function safeFileName(name: string, fallback = 'download'): string {
  const clean = name
    .replace(/[\\/:*?"<>|\u0000-\u001f\u007f]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/^\.+|[. ]+$/g, '');
  return clean || fallback;
}

function make(base: Pick<RequestOptions, 'global' | 'household'>) {
  return {
    get: <T>(path: string, opts?: RequestOptions) => request<T>('GET', path, undefined, { ...opts, ...base }),
    post: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('POST', path, body ?? {}, { ...opts, ...base }),
    put: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('PUT', path, body ?? {}, { ...opts, ...base }),
    patch: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('PATCH', path, body ?? {}, { ...opts, ...base }),
    del: <T = void>(path: string, opts?: RequestOptions) => request<T>('DELETE', path, undefined, { ...opts, ...base }),
    /** POST a file as the raw request body (for example a household file to restore). */
    postFile: <T>(path: string, file: Blob, opts?: RequestOptions) =>
      request<T>('POST', path, new RawBody(file, 'application/octet-stream'), { ...opts, ...base }),
    /**
     * GET a file and hand it to the browser as a download, named as the server says (else
     * `fallbackName`), cleaned of characters file names can't have; resolves with the file name used.
     */
    download: async (path: string, fallbackName = 'download', opts?: RequestOptions): Promise<string> => {
      const res = await request<Response>('GET', path, undefined, { ...opts, ...base, raw: true });
      const blob = await res.blob();
      const name = safeFileName(downloadFileName(res.headers.get('Content-Disposition'), fallbackName), safeFileName(fallbackName));
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 5000);
      return name;
    },
    /** Address of an endpoint (for <a href>). */
    url: (path: string) => buildUrl(path, base),
  };
}

/** Requests for the open household (`api.*`), any household (`api.for(id)`) or the whole server (`api.global`). */
export const api = { ...make({}), global: make({ global: true }), for: (id: string) => make({ household: id }) };
