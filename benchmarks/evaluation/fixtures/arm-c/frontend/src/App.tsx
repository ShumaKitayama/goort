import { useMemo, useRef, useState } from 'react';
import {
  createApiClient,
  type GoortResult,
  type ProblemDetails,
  type TasksListResponse,
} from './gen/sdk/index.js';

type TaskItem = TasksListResponse['items'][number];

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
  const [token, setToken] = useState('');
  const [tenantId, setTenantId] = useState('tenant-alpha');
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
    return createApiClient({
      baseUrl,
      fetch: trackedFetch,
      getBearerToken: () => tokenRef.current || undefined,
    });
  }, []);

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

  async function onAbortList() {
    const controller = new AbortController();
    controller.abort();
    await onListTasks(controller.signal);
  }

  return (
    <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 720, margin: '2rem auto', padding: '0 1rem' }}>
      <h1>Tasks Starter</h1>

      <section style={{ marginBottom: '1rem' }}>
        <label>
          Tenant:{' '}
          <input
            data-testid="tenant-input"
            value={tenantId}
            onChange={(e) => setTenantId(e.target.value)}
          />
        </label>{' '}
        <label>
          Bearer Token:{' '}
          <input
            data-testid="token-input"
            type="password"
            placeholder="Enter synthetic fixture token"
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
        </label>
      </section>

      <section style={{ marginBottom: '1rem' }}>
        <button data-testid="list-btn" onClick={() => onListTasks()}>
          List Tasks
        </button>{' '}
        <button data-testid="abort-btn" onClick={onAbortList}>
          Abort List
        </button>
      </section>

      <section>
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
            {t.id} | {t.title}
          </li>
        ))}
      </ul>
    </main>
  );
}
