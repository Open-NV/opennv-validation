import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultSelector } from '../components/conditionModel';
import { FallbackOpenNvApi, HttpOpenNvApi } from './client';
import { MockOpenNvApi } from './mock';

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => typeof body === 'string' ? body : JSON.stringify(body),
  } as Response;
}

function stubFetch(...responses: Array<Response | Error>) {
  const fetchMock = vi.fn();
  for (const response of responses) {
    if (response instanceof Error) fetchMock.mockRejectedValueOnce(response);
    else fetchMock.mockResolvedValueOnce(response);
  }
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('HttpOpenNvApi', () => {
  it('maps runs without inventing actor, outcome, or provenance data', async () => {
    const fetchMock = stubFetch(jsonResponse({
      id: 'run-live-1', kind: 'validation', mode: 'emulated', name: 'Baseline comparison', state: 'completed',
      suite: 'core-health', commands: ['show version'], baselineRun: 'run-before-1', inventorySnapshot: 'snap-42',
      revisionLock: { inventory: 'sha256:inventory', validation: 'abc123', outputfsm: 'def456' },
      targetCount: 5, taskCount: 5, completedCount: 5, passedCount: 1, failedCount: 1, errorCount: 1, unknownCount: 0,
      unsupportedCount: 1, skippedCount: 1,
      createdAt: '2026-08-16T01:00:00Z', startedAt: '2026-08-16T01:00:01Z', finishedAt: '2026-08-16T01:00:03Z',
    }));
    const api = new HttpOpenNvApi('https://api.example.test/v1', 'viewer-token');

    const run = await api.getRun('run-live-1');

    expect(run).toMatchObject({
      id: 'run-live-1', type: 'validation', baselineRun: 'run-before-1', inventorySnapshot: 'snap-42',
      targets: 5, tasks: 5, completed: 5, pass: 1, fail: 1, error: 1, unknown: 0, unsupported: 1, skipped: 1,
      actor: 'not reported by API', synthetic: false,
    });
    expect(run.revisionLock).toEqual({ inventory: 'sha256:inventory', validation: 'abc123', outputfsm: 'def456' });
    expect(fetchMock).toHaveBeenCalledWith('https://api.example.test/v1/runs/run-live-1', expect.objectContaining({
      headers: expect.objectContaining({ Authorization: 'Bearer viewer-token' }),
    }));
  });

  it('sends baseline and immutable snapshot identifiers when creating a validation run', async () => {
    const fetchMock = stubFetch(jsonResponse({
      id: 'run-new', kind: 'validation', mode: 'emulated', name: 'Compare', state: 'queued', suite: 'core-health',
      commands: [], baselineRun: 'run-before-1', inventorySnapshot: 'snap-42', revisionLock: {},
      targetCount: 4, taskCount: 4, completedCount: 0, passedCount: 0, failedCount: 0, errorCount: 0,
      unknownCount: 0, unsupportedCount: 0, skippedCount: 0,
      createdAt: '2026-08-16T01:00:00Z',
    }));
    const api = new HttpOpenNvApi('https://api.example.test/v1');

    const run = await api.createRun({
      name: 'Compare', mode: 'emulated', commands: [], selector: defaultSelector, targetEstimate: 4,
      suite: 'core-health', baselineRun: 'run-before-1', inventorySnapshot: 'snap-42',
    });

    expect(run.baselineRun).toBe('run-before-1');
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(String(init.body))).toMatchObject({
      kind: 'validation', mode: 'emulated', suite: 'core-health', baselineRun: 'run-before-1', inventorySnapshot: 'snap-42',
    });
    expect(init.headers).toEqual(expect.objectContaining({ 'Idempotency-Key': expect.any(String) }));
  });

  it('preserves paginated result baselines and maps snapshot preview devices', async () => {
    const result = {
      runId: 'run-live-1', taskId: 'task-1', deviceId: 'device-1', deviceName: 'edge-1', platform: 'cisco_iosxe',
      command: 'show version', state: 'succeeded', output: 'Cisco IOS XE', parsed: { version: '17.9.5' },
      baseline: { version: '17.6.4' }, startedAt: '2026-08-16T01:00:01Z', finishedAt: '2026-08-16T01:00:02Z',
      attempt: 1, backend: 'nornir', synthetic: false,
    };
    const snapshot = { id: 'snap-42', source: 'nautobot', revision: 'sha256:inventory', deviceCount: 1, quality: 'complete', createdAt: '2026-08-16T00:59:00Z' };
    const backendDevice = {
      id: 'device-1', name: 'edge-1', platform: 'cisco_iosxe', managementAddress: '192.0.2.10', role: 'edge', site: 'dfw',
      status: 'active', osVersion: '17.9.5', imageFile: 'packages.conf', tags: ['critical'], customFields: { region: 'us-central' },
    };
    const fetchMock = stubFetch(
      jsonResponse({ items: [result], total: 2, nextCursor: 'cursor-2' }),
      jsonResponse({ items: [snapshot], total: 1 }),
      jsonResponse({ total: 1, byPlatform: { cisco_iosxe: 1 }, sample: [backendDevice], truncated: false, inventorySnapshot: 'snap-42', inventoryRevision: 'sha256:inventory' }),
    );
    const api = new HttpOpenNvApi('https://api.example.test/v1');

    const page = await api.getRunResults('run-live-1', 'cursor/1');
    const snapshots = await api.getInventorySnapshots();
    const preview = await api.previewTargets(defaultSelector, 'snap-42');

    expect(page).toEqual({ items: [result], total: 2, nextCursor: 'cursor-2' });
    expect(page.items[0].baseline).toEqual({ version: '17.6.4' });
    expect(snapshots).toEqual([snapshot]);
    expect(preview).toMatchObject({ total: 1, inventorySnapshot: 'snap-42', inventoryRevision: 'sha256:inventory' });
    expect(preview.sample[0]).toMatchObject({
      name: 'edge-1', managementIp: '192.0.2.10', platformLabel: 'Cisco IOS XE', region: 'us-central', image: 'packages.conf',
    });
    expect(preview.sample[0].lastSeen).toBeUndefined();
    expect(String(fetchMock.mock.calls[0][0])).toContain('cursor=cursor%2F1');
    expect(JSON.parse(String((fetchMock.mock.calls[2][1] as RequestInit).body))).toMatchObject({ inventorySnapshot: 'snap-42' });
  });

  it('normalizes nullable run evidence collections to empty arrays', async () => {
    stubFetch(
      jsonResponse({ items: null, total: 0, nextCursor: null }),
      jsonResponse({ items: null, total: 0 }),
    );
    const api = new HttpOpenNvApi('https://api.example.test/v1');

    await expect(api.getRunResults('run-immediate')).resolves.toEqual({ items: [], total: 0, nextCursor: null });
    await expect(api.getRunEvents('run-immediate')).resolves.toEqual([]);
  });

  it('classifies backend demo mode from observed health state', async () => {
    stubFetch(jsonResponse({ status: 'ok', demoMode: true }));
    const api = new HttpOpenNvApi('https://api.example.test/v1');

    await expect(api.status()).resolves.toMatchObject({ mode: 'demo', baseUrl: 'https://api.example.test/v1' });
  });
});

describe('FallbackOpenNvApi', () => {
  it('never converts an HTTP response error into synthetic demo data', async () => {
    const fetchMock = stubFetch(jsonResponse({ error: 'unauthorized' }, 401));
    const fallback = new MockOpenNvApi();
    const fallbackSpy = vi.spyOn(fallback, 'getRuns');
    const api = new FallbackOpenNvApi(new HttpOpenNvApi('https://api.example.test/v1'), fallback);

    await expect(api.getRuns()).rejects.toThrow('OpenNV API 401');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fallbackSpy).not.toHaveBeenCalled();
  });

  it('uses synthetic fallback only for a network-level TypeError', async () => {
    stubFetch(new TypeError('network unavailable'));
    const fallback = new MockOpenNvApi();
    const fallbackSpy = vi.spyOn(fallback, 'getRuns');
    const api = new FallbackOpenNvApi(new HttpOpenNvApi('https://api.example.test/v1'), fallback);

    const runs = await api.getRuns();

    expect(runs.length).toBeGreaterThan(0);
    expect(runs.every((run) => run.synthetic)).toBe(true);
    expect(fallbackSpy).toHaveBeenCalledTimes(1);
  });

  it('does not treat response-shape TypeErrors as network failures', async () => {
    const malformedResponse = {
      ...jsonResponse({}),
      json: async () => { throw new TypeError('malformed JSON'); },
    } as Response;
    stubFetch(malformedResponse);
    const fallback = new MockOpenNvApi();
    const fallbackSpy = vi.spyOn(fallback, 'getRuns');
    const api = new FallbackOpenNvApi(new HttpOpenNvApi('https://api.example.test/v1'), fallback);

    await expect(api.getRuns()).rejects.toBeInstanceOf(TypeError);
    expect(fallbackSpy).not.toHaveBeenCalled();
  });
});
