import { useMemo, useRef, useState } from 'react';
import {
  createApiClient as createBearerApiClient,
  type TasksListResponse,
  type ProblemDetails,
  type GoortResult,
} from './gen/sdk-bearer/index.js';
import { createApiClient as createCookieApiClient } from './gen/sdk-cookie/index.js';

type TaskItem = TasksListResponse['items'][number];
type Profile = 'bearer' | 'cookie';

function initialProfile(): Profile {
  const p = new URLSearchParams(window.location.search).get('profile');
  return p === 'cookie' ? 'cookie' : 'bearer';
}

function formatError(res: Extract<GoortResult<unknown, ProblemDetails>, { ok: false }>): string {
  switch (res.kind) {
    case 'validation_error':
      return `validation_error (${res.section}${res.field ? '.' + res.field : ''}): ${res.message}`;
    case 'known_problem':
      return `known_problem [${res.status}] ${res.problem.code ?? res.problem.title}: ${res.problem.detail ?? ''}`;
    case 'unknown_problem':
      return `unknown_problem [${res.status}] ${res.code ?? res.title ?? ''}`;
    case 'decode_error':
      return `decode_error (${res.reason}): ${res.message}`;
    case 'transport_error':
      return `transport_error: ${res.message}`;
    case 'aborted':
      return 'aborted';
    default:
      return 'unexpected_error';
  }
}

export function App() {
  const [profile, setProfile] = useState<Profile>(initialProfile);
  const [token, setToken] = useState('');
  const [tenantId, setTenantId] = useState('tenant-alpha');
  const [title, setTitle] = useState('');
  const [note, setNote] = useState('');
  const [healthText, setHealthText] = useState('idle');
  const [whoamiText, setWhoamiText] = useState('idle');
  const [statusText, setStatusText] = useState('idle');
  const [errorText, setErrorText] = useState('');
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [fetchCount, setFetchCount] = useState(0);
  const tokenRef = useRef(token);
  tokenRef.current = token;

  const client = useMemo(() => {
    const baseUrl = window.location.origin;
    const trackedFetch: typeof fetch = async (input, init) => {
      setFetchCount((c) => c + 1);
      return window.fetch(input, init);
    };
    if (profile === 'bearer') {
      return createBearerApiClient({
        baseUrl,
        fetch: trackedFetch,
        getBearerToken: () => tokenRef.current || undefined,
      });
    }
    return createCookieApiClient({
      baseUrl,
      fetch: trackedFetch,
      credentials: 'same-origin',
    });
  }, [profile]);

  async function onHealth() {
    setErrorText('');
    const res = await client.tasksHealth({});
    if (res.ok) {
      setHealthText(`${res.data.status} (${res.data.mode})`);
    } else {
      setErrorText(formatError(res));
    }
  }

  async function onCookieLogin() {
    setErrorText('');
    setFetchCount((c) => c + 1);
    const resp = await window.fetch('/api/session/login', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ token }),
    });
    if (!resp.ok) {
      setErrorText(`cookie login failed: HTTP ${resp.status}`);
      return;
    }
    const data = (await resp.json()) as { principal: string; tenantId: string };
    setStatusText(`cookie session active for ${data.principal} (${data.tenantId})`);
  }

  async function onCookieLogout() {
    setErrorText('');
    setFetchCount((c) => c + 1);
    await window.fetch('/api/session/logout', {
      method: 'POST',
      credentials: 'same-origin',
    });
    setStatusText('cookie session cleared');
  }

  async function onWhoAmI() {
    setErrorText('');
    const res = await client.tasksWhoami({});
    if (res.ok) {
      setWhoamiText(`${res.data.principal} (${res.data.mode})`);
    } else {
      setErrorText(formatError(res));
    }
  }

  async function onListTasks(signal?: AbortSignal) {
    setErrorText('');
    const res = await client.tasksList({ path: { tenantId } }, signal ? { signal } : undefined);
    if (res.ok) {
      setTasks(res.data.items);
      setStatusText(`loaded ${res.data.items.length} task(s) for ${res.data.tenantId}`);
    } else {
      setErrorText(formatError(res));
    }
  }

  async function onCreateTask() {
    setErrorText('');
    const body = note.trim() === '' ? { title } : { title, note };
    const res = await client.tasksCreate({
      path: { tenantId },
      body,
    });
    if (res.ok) {
      setStatusText(`created task ${res.data.item.id}: ${res.data.item.title}`);
      await onListTasks();
    } else {
      setErrorText(formatError(res));
    }
  }

  async function onAbortList() {
    const controller = new AbortController();
    controller.abort();
    await onListTasks(controller.signal);
  }

  return (
    <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 720, margin: '2rem auto', padding: '0 1rem' }}>
      <h1>GOort Fullstack Example (P1b-2a)</h1>

      <section style={{ marginBottom: '1rem' }}>
        <label>
          Profile:{' '}
          <select
            data-testid="profile-select"
            value={profile}
            onChange={(e) => setProfile(e.target.value as Profile)}
          >
            <option value="bearer">bearer</option>
            <option value="cookie">cookie</option>
          </select>
        </label>{' '}
        <label>
          Tenant:{' '}
          <input
            data-testid="tenant-input"
            value={tenantId}
            onChange={(e) => setTenantId(e.target.value)}
          />
        </label>
      </section>

      <section style={{ marginBottom: '1rem' }}>
        <label>
          Fixture Token:{' '}
          <input
            data-testid="token-input"
            type="password"
            placeholder="Enter synthetic fixture token"
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
        </label>{' '}
        {profile === 'cookie' && (
          <>
            <button data-testid="cookie-login-btn" onClick={onCookieLogin}>
              Cookie Login
            </button>{' '}
            <button data-testid="cookie-logout-btn" onClick={onCookieLogout}>
              Cookie Logout
            </button>
          </>
        )}
      </section>

      <section style={{ marginBottom: '1rem' }}>
        <button data-testid="health-btn" onClick={onHealth}>
          Public Health
        </button>{' '}
        <button data-testid="whoami-btn" onClick={onWhoAmI}>
          Auth WhoAmI
        </button>{' '}
        <button data-testid="list-btn" onClick={() => onListTasks()}>
          List Tasks
        </button>{' '}
        <button data-testid="abort-btn" onClick={onAbortList}>
          Abort List
        </button>
      </section>

      <section style={{ marginBottom: '1rem' }}>
        <input
          data-testid="title-input"
          placeholder="Task title (min 3 chars)"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />{' '}
        <input
          data-testid="note-input"
          placeholder="Optional note"
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />{' '}
        <button data-testid="create-btn" onClick={onCreateTask}>
          Create Task
        </button>
      </section>

      <section>
        <div>
          Health: <span data-testid="health-out">{healthText}</span>
        </div>
        <div>
          WhoAmI: <span data-testid="whoami-out">{whoamiText}</span>
        </div>
        <div>
          Status: <span data-testid="status-out">{statusText}</span>
        </div>
        <div>
          Fetch Count: <span data-testid="fetch-count">{fetchCount}</span>
        </div>
        <div>
          Error: <span data-testid="error-out">{errorText}</span>
        </div>
      </section>

      <ul data-testid="tasks-list">
        {tasks.map((t) => (
          <li key={t.id} data-testid={`task-${t.id}`}>
            {t.id} | {t.title} {t.note ? `(${t.note})` : ''}
          </li>
        ))}
      </ul>
    </main>
  );
}
