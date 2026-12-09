// API client برای ارتباط با backend در مدیریت session token ها
// این فایل توابع کمکی برای استفاده در کامپوننت‌های React فراهم می‌کنه

const API_BASE = '';

export interface SessionTokenEntry {
  token: string;
  access_token: string;
  email: string;
  account_id: string;
  last_refresh: string;
  last_error: string;
  valid: boolean;
  refresh_count: number;
  added_at: string;
}

export interface SessionTokensResponse {
  tokens: SessionTokenEntry[];
  count: number;
}

export interface SessionTokenStats {
  total: number;
  valid: number;
  invalid: number;
  last_refresh: string;
}

export interface AddTokenResponse {
  message: string;
  entry: SessionTokenEntry;
  valid: boolean;
}

/**
 * لیست همه session token ها رو می‌گیره
 */
export async function listSessionTokens(): Promise<SessionTokensResponse> {
  const res = await fetch(`${API_BASE}/admin/session-tokens`);
  if (!res.ok) {
    throw new Error(`Failed to list tokens: ${res.status}`);
  }
  return res.json();
}

/**
 * یک session token جدید اضافه می‌کنه
 * @param sessionToken مقدار cookie __Secure-next-auth.session-token از chatgpt.com
 */
export async function addSessionToken(sessionToken: string): Promise<AddTokenResponse> {
  const res = await fetch(`${API_BASE}/admin/session-tokens`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_token: sessionToken }),
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || data.message || `HTTP ${res.status}`);
  }
  return data;
}

/**
 * یک session token رو با index حذف می‌کنه
 */
export async function deleteSessionToken(index: number): Promise<{ message: string }> {
  const res = await fetch(`${API_BASE}/admin/session-tokens/${index}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  return res.json();
}

/**
 * همه session token ها رو force-refresh می‌کنه
 */
export async function refreshAllSessionTokens(): Promise<{ message: string; stats: SessionTokenStats }> {
  const res = await fetch(`${API_BASE}/admin/session-tokens/refresh`, {
    method: 'POST',
  });
  const data = await res.json();
  if (!res.ok && res.status !== 202) {
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  return data;
}

/**
 * آمار کلی session token ها
 */
export async function getSessionTokenStats(): Promise<SessionTokenStats> {
  const res = await fetch(`${API_BASE}/admin/session-tokens/stats`);
  if (!res.ok) {
    throw new Error(`Failed to get stats: ${res.status}`);
  }
  return res.json();
}
