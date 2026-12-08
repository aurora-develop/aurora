import React, { useState, useEffect, useCallback } from 'react';

/**
 * SessionTokenManager - کامپوننت مدیریت session token ها از React UI
 *
 * این کامپوننت به ادمین اجازه میده:
 *   - session token جدید اضافه کنه (از مرورگر ChatGPT کپی می‌شه)
 *   - لیست token های موجود رو ببینه (با وضعیت معتبر/نامعتبر)
 *   - token ها رو حذف کنه
 *   - همه رو force-refresh کنه
 *   - آمار کلی ببینه
 *
 * نحوه پیدا کردن session token:
 *   1. در مرورگر به chatgpt.com لاگین کن
 *   2. F12 بزن → Application tab → Cookies → chatgpt.com
 *   3. cookie با نام "__Secure-next-auth.session-token" رو پیدا کن
 *   4. value اون رو کپی کن و اینجا پیست کن
 */

interface SessionTokenEntry {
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

interface Stats {
  total: number;
  valid: number;
  invalid: number;
  last_refresh: string;
}

const API_BASE = '';

export const SessionTokenManager: React.FC = () => {
  const [tokens, setTokens] = useState<SessionTokenEntry[]>([]);
  const [stats, setStats] = useState<Stats | null>(null);
  const [newToken, setNewToken] = useState('');
  const [loading, setLoading] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [message, setMessage] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  const showMessage = (type: 'success' | 'error', text: string) => {
    setMessage({ type, text });
    setTimeout(() => setMessage(null), 5000);
  };

  const fetchTokens = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/admin/session-tokens`);
      if (!res.ok) throw new Error('Failed to fetch tokens');
      const data = await res.json();
      setTokens(data.tokens || []);
    } catch (err) {
      showMessage('error', `خطا در بارگذاری token ها: ${err.message}`);
    }
  }, []);

  const fetchStats = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/admin/session-tokens/stats`);
      if (!res.ok) throw new Error('Failed to fetch stats');
      const data = await res.json();
      setStats(data);
    } catch (err) {
      console.error('Stats error:', err);
    }
  }, []);

  useEffect(() => {
    fetchTokens();
    fetchStats();
    // refresh هر ۳۰ ثانیه
    const interval = setInterval(() => {
      fetchTokens();
      fetchStats();
    }, 30000);
    return () => clearInterval(interval);
  }, [fetchTokens, fetchStats]);

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newToken.trim()) {
      showMessage('error', 'لطفاً session token را وارد کنید');
      return;
    }
    setLoading(true);
    try {
      const res = await fetch(`${API_BASE}/admin/session-tokens`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_token: newToken.trim() }),
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || data.message || 'Failed to add token');
      }
      showMessage('success', data.message || 'Token با موفقیت اضافه شد');
      setNewToken('');
      await fetchTokens();
      await fetchStats();
    } catch (err) {
      showMessage('error', `خطا: ${err.message}`);
    } finally {
      setLoading(false);
    }
  };

  const handleDelete = async (index: number) => {
    if (!confirm('آیا از حذف این token مطمئن هستید؟')) return;
    try {
      const res = await fetch(`${API_BASE}/admin/session-tokens/${index}`, {
        method: 'DELETE',
      });
      if (!res.ok) throw new Error('Failed to delete token');
      showMessage('success', 'Token حذف شد');
      await fetchTokens();
      await fetchStats();
    } catch (err) {
      showMessage('error', `خطا در حذف: ${err.message}`);
    }
  };

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      const res = await fetch(`${API_BASE}/admin/session-tokens/refresh`, {
        method: 'POST',
      });
      const data = await res.json();
      if (!res.ok && res.status !== 202) {
        throw new Error(data.error || 'Refresh failed');
      }
      showMessage('success', data.message || 'Refresh انجام شد');
      await fetchTokens();
      await fetchStats();
    } catch (err) {
      showMessage('error', `خطا در refresh: ${err.message}`);
    } finally {
      setRefreshing(false);
    }
  };

  const formatDate = (dateStr: string) => {
    if (!dateStr) return '-';
    try {
      const d = new Date(dateStr);
      return d.toLocaleString('fa-IR');
    } catch {
      return dateStr;
    }
  };

  return (
    <div style={styles.container}>
      <h2 style={styles.title}>مدیریت Session Token ها</h2>

      <div style={styles.helpBox}>
        <h3 style={styles.helpTitle}>راهنمای پیدا کردن session token:</h3>
        <ol style={styles.helpList}>
          <li>در مرورگر به <a href="https://chatgpt.com" target="_blank" rel="noopener">chatgpt.com</a> لاگین کن</li>
          <li>کلید <code style={styles.code}>F12</code> را بزن → تب <strong>Application</strong></li>
          <li>بخش <strong>Cookies</strong> → <code style={styles.code}>chatgpt.com</code></li>
          <li>cookie با نام <code style={styles.code}>__Secure-next-auth.session-token</code> را پیدا کن</li>
          <li>value آن را کپی کن و در کادر زیر پیست کن</li>
        </ol>
      </div>

      {message && (
        <div style={{
          ...styles.message,
          ...(message.type === 'success' ? styles.messageSuccess : styles.messageError)
        }}>
          {message.text}
        </div>
      )}

      <form onSubmit={handleAdd} style={styles.form}>
        <textarea
          value={newToken}
          onChange={(e) => setNewToken(e.target.value)}
          placeholder="session token را اینجا پیست کنید (مقدار __Secure-next-auth.session-token)"
          style={styles.textarea}
          rows={3}
          disabled={loading}
        />
        <button
          type="submit"
          style={{ ...styles.button, ...styles.buttonPrimary }}
          disabled={loading || !newToken.trim()}
        >
          {loading ? 'در حال اضافه کردن...' : 'افزودن Token'}
        </button>
      </form>

      <div style={styles.statsBar}>
        <div style={styles.statItem}>
          <span style={styles.statLabel}>کل:</span>
          <span style={styles.statValue}>{stats?.total ?? 0}</span>
        </div>
        <div style={styles.statItem}>
          <span style={styles.statLabel}>معتبر:</span>
          <span style={{ ...styles.statValue, color: '#16a34a' }}>{stats?.valid ?? 0}</span>
        </div>
        <div style={styles.statItem}>
          <span style={styles.statLabel}>نامعتبر:</span>
          <span style={{ ...styles.statValue, color: '#dc2626' }}>{stats?.invalid ?? 0}</span>
        </div>
        <button
          onClick={handleRefresh}
          style={{ ...styles.button, ...styles.buttonSecondary }}
          disabled={refreshing}
        >
          {refreshing ? 'در حال refresh...' : '↻ Refresh همه'}
        </button>
      </div>

      <div style={styles.tableContainer}>
        <table style={styles.table}>
          <thead>
            <tr style={styles.tableHeaderRow}>
              <th style={styles.th}>#</th>
              <th style={styles.th}>Token</th>
              <th style={styles.th}>ایمیل</th>
              <th style={styles.th}>وضعیت</th>
              <th style={styles.th}>آخرین refresh</th>
              <th style={styles.th}>تعداد refresh</th>
              <th style={styles.th}>خطا</th>
              <th style={styles.th}>عملیات</th>
            </tr>
          </thead>
          <tbody>
            {tokens.length === 0 ? (
              <tr>
                <td colSpan={8} style={styles.emptyRow}>
                  هنوز هیچ session token ای اضافه نشده. اولین token را اضافه کنید تا access token خودکار استخراج شود.
                </td>
              </tr>
            ) : (
              tokens.map((t, i) => (
                <tr key={i} style={styles.tableRow}>
                  <td style={styles.td}>{i + 1}</td>
                  <td style={{ ...styles.td, fontFamily: 'monospace', fontSize: '12px' }}>
                    {t.token}
                  </td>
                  <td style={styles.td}>{t.email || '-'}</td>
                  <td style={styles.td}>
                    {t.valid ? (
                      <span style={styles.badgeValid}>✓ معتبر</span>
                    ) : (
                      <span style={styles.badgeInvalid}>✗ نامعتبر</span>
                    )}
                  </td>
                  <td style={styles.td}>{formatDate(t.last_refresh)}</td>
                  <td style={styles.td}>{t.refresh_count}</td>
                  <td style={{ ...styles.td, color: '#dc2626', fontSize: '12px' }}>
                    {t.last_error || '-'}
                  </td>
                  <td style={styles.td}>
                    <button
                      onClick={() => handleDelete(i)}
                      style={{ ...styles.button, ...styles.buttonDanger, padding: '4px 12px' }}
                    >
                      حذف
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
};

const styles: { [key: string]: React.CSSProperties } = {
  container: {
    maxWidth: '1000px',
    margin: '0 auto',
    padding: '20px',
    fontFamily: 'Tahoma, Arial, sans-serif',
    direction: 'rtl',
  },
  title: {
    color: '#1a1a1a',
    marginBottom: '20px',
    fontSize: '24px',
  },
  helpBox: {
    background: '#f0f9ff',
    border: '1px solid #bae6fd',
    borderRadius: '8px',
    padding: '15px 20px',
    marginBottom: '20px',
  },
  helpTitle: {
    margin: '0 0 10px 0',
    fontSize: '15px',
    color: '#0369a1',
  },
  helpList: {
    margin: 0,
    paddingRight: '20px',
    fontSize: '13px',
    color: '#475569',
    lineHeight: '1.8',
  },
  code: {
    background: '#e2e8f0',
    padding: '2px 6px',
    borderRadius: '4px',
    fontFamily: 'monospace',
    fontSize: '12px',
    direction: 'ltr',
    display: 'inline-block',
  },
  message: {
    padding: '12px 16px',
    borderRadius: '6px',
    marginBottom: '15px',
    fontSize: '14px',
  },
  messageSuccess: {
    background: '#dcfce7',
    color: '#166534',
    border: '1px solid #86efac',
  },
  messageError: {
    background: '#fee2e2',
    color: '#991b1b',
    border: '1px solid #fca5a5',
  },
  form: {
    display: 'flex',
    gap: '10px',
    marginBottom: '20px',
    alignItems: 'flex-end',
  },
  textarea: {
    flex: 1,
    padding: '10px',
    border: '1px solid #cbd5e1',
    borderRadius: '6px',
    fontFamily: 'monospace',
    fontSize: '13px',
    resize: 'vertical',
    direction: 'ltr',
  },
  button: {
    padding: '10px 20px',
    border: 'none',
    borderRadius: '6px',
    cursor: 'pointer',
    fontSize: '14px',
    fontWeight: 600,
    transition: 'opacity 0.2s',
  },
  buttonPrimary: {
    background: '#2563eb',
    color: 'white',
  },
  buttonSecondary: {
    background: '#64748b',
    color: 'white',
  },
  buttonDanger: {
    background: '#dc2626',
    color: 'white',
  },
  statsBar: {
    display: 'flex',
    gap: '20px',
    alignItems: 'center',
    background: '#f8fafc',
    padding: '12px 20px',
    borderRadius: '8px',
    marginBottom: '15px',
    border: '1px solid #e2e8f0',
  },
  statItem: {
    display: 'flex',
    gap: '6px',
    alignItems: 'center',
  },
  statLabel: {
    fontSize: '13px',
    color: '#64748b',
  },
  statValue: {
    fontSize: '18px',
    fontWeight: 'bold',
    color: '#1e293b',
  },
  tableContainer: {
    overflowX: 'auto',
    border: '1px solid #e2e8f0',
    borderRadius: '8px',
  },
  table: {
    width: '100%',
    borderCollapse: 'collapse',
    fontSize: '13px',
  },
  tableHeaderRow: {
    background: '#f1f5f9',
  },
  th: {
    padding: '10px 12px',
    textAlign: 'right',
    fontWeight: 600,
    color: '#475569',
    borderBottom: '2px solid #e2e8f0',
    whiteSpace: 'nowrap',
  },
  tableRow: {
    borderBottom: '1px solid #f1f5f9',
  },
  tableRowHover: {
    background: '#f8fafc',
  },
  td: {
    padding: '10px 12px',
    color: '#1e293b',
    verticalAlign: 'middle',
  },
  emptyRow: {
    padding: '30px',
    textAlign: 'center',
    color: '#64748b',
    fontSize: '14px',
  },
  badgeValid: {
    background: '#dcfce7',
    color: '#166534',
    padding: '3px 10px',
    borderRadius: '12px',
    fontSize: '12px',
    fontWeight: 600,
  },
  badgeInvalid: {
    background: '#fee2e2',
    color: '#991b1b',
    padding: '3px 10px',
    borderRadius: '12px',
    fontSize: '12px',
    fontWeight: 600,
  },
};

export default SessionTokenManager;
