import { MockOpenNvApi } from './mock';
import type {
  ApiStatus, CommandProfile, ConditionGroup, ConditionNode, CreateRunInput, DashboardSummary, Device,
  EmulatorDefinition, EventRecord, InventorySnapshot, OpenNvApi, PlatformId, Repository, ResultPage, Run,
  RunState, TargetPreview, TaskResult, ValidationSuite,
} from './types';

type RequestInitWithSignal = RequestInit & { signal?: AbortSignal };
type Envelope<T> = { items: T | null; total: number };

interface BackendDevice {
  id: string; name: string; platform: PlatformId; managementAddress: string; role: string;
  site: string; status: string; osVersion?: string; imageFile?: string; tags?: string[];
  customFields?: Record<string, unknown>;
}
interface BackendRun {
  id: string; kind: 'commands' | 'validation'; mode: 'real' | 'emulated'; name: string;
  state: string; commands?: string[]; suite?: string; revisionLock?: Record<string, string>;
  baselineRun?: string;
  targetCount: number; taskCount: number; completedCount: number; passedCount: number;
  failedCount: number; errorCount: number; unknownCount: number; unsupportedCount: number; skippedCount: number;
  createdAt: string; startedAt?: string; finishedAt?: string;
  inventorySnapshot: string;
}
interface BackendSuite {
  name: string; version: string; description: string; platforms: PlatformId[];
  checks: Array<{ id: string; name?: string; command: string; severity?: string }>;
}
interface BackendRepository {
  id: string; name: string; kind: 'validation' | 'outputfsm' | 'inventory'; url: string;
  branch: string; revision?: string; state: string; lastSync?: string;
}
interface BackendDashboard {
  deviceCount: number; runsByState: Record<string, number>; commandDefinitionCount: number;
  validationSuiteCount: number; inventoryFreshness: string; inventoryAgeHours?: number;
  activeRuns?: number; queuedTasks?: number; validationFailures?: number; parserCoverage?: number;
  cellUtilization?: number | null; dailyOutcomes?: DashboardSummary['dailyOutcomes'];
}

const platformLabels: Record<PlatformId, string> = {
  cisco_ios: 'Cisco IOS', cisco_iosxe: 'Cisco IOS XE', cisco_nxos: 'Cisco NX-OS',
  cisco_iosxr: 'Cisco IOS XR', arista_eos: 'Arista EOS', juniper_junos: 'Juniper Junos',
  f5_tmos: 'F5 BIG-IP TMOS', citrix_adc: 'Citrix ADC / NetScaler',
};

class ApiNetworkError extends Error {
  constructor(cause: TypeError) {
    super(`OpenNV API network failure: ${cause.message}`, { cause });
    this.name = 'ApiNetworkError';
  }
}

export class HttpOpenNvApi implements OpenNvApi {
  constructor(private readonly baseUrl: string, private readonly token?: string) {}

  private async request<T>(path: string, init?: RequestInitWithSignal): Promise<T> {
    let response: Response;
    try {
      response = await fetch(`${this.baseUrl}${path}`, {
        ...init,
        headers: { Accept: 'application/json', 'Content-Type': 'application/json', ...(this.token ? { Authorization: `Bearer ${this.token}` } : {}), ...init?.headers },
      });
    } catch (error) {
      if (error instanceof TypeError) throw new ApiNetworkError(error);
      throw error;
    }
    if (!response.ok) throw new Error(`OpenNV API ${response.status}: ${await response.text()}`);
    return response.json() as Promise<T>;
  }

  getDashboard = async (): Promise<DashboardSummary> => {
    const value = await this.request<BackendDashboard>('/dashboard');
    const age = Number.parseInt(value.inventoryFreshness, 10);
    return {
      activeRuns: value.activeRuns ?? (value.runsByState.running ?? 0) + (value.runsByState.queued ?? 0),
      queuedTasks: value.queuedTasks ?? 0,
      validationFailures: value.validationFailures ?? 0,
      inventoryDevices: value.deviceCount,
      inventoryAgeHours: Number.isFinite(age) ? age : 0,
      parserCoverage: value.parserCoverage ?? (value.commandDefinitionCount >= 160 ? 100 : value.commandDefinitionCount / 1.6),
      cellUtilization: value.cellUtilization ?? null,
      dailyOutcomes: value.dailyOutcomes ?? [],
    };
  };

  getDevices = async (): Promise<Device[]> => {
    const response = await this.request<Envelope<BackendDevice[]>>('/devices?limit=1000');
    return arrayOrEmpty<BackendDevice>(response.items).map(mapDevice);
  };

  getRuns = async (): Promise<Run[]> => {
    const response = await this.request<Envelope<BackendRun[]>>('/runs');
    return arrayOrEmpty<BackendRun>(response.items).map(mapRun);
  };
  getRun = async (id: string): Promise<Run> => mapRun(await this.request<BackendRun>(`/runs/${id}`));
  getRunResults = async (id: string, cursor?: string): Promise<ResultPage> => {
    const query = new URLSearchParams({ limit: '1000' });
    if (cursor) query.set('cursor', cursor);
    const page = await this.request<{ items: TaskResult[] | null; total: number | null; nextCursor?: string | null }>(`/runs/${id}/results?${query}`);
    const items = arrayOrEmpty<TaskResult>(page.items);
    return { items, total: Number.isFinite(page.total) ? Number(page.total) : items.length, nextCursor: page.nextCursor || null };
  };
  getRunEvents = async (id: string): Promise<EventRecord[]> => arrayOrEmpty<EventRecord>((await this.request<Envelope<EventRecord[]>>(`/runs/${id}/events`)).items);
  createRun = async (input: CreateRunInput): Promise<Run> => {
    if (input.mode === 'hybrid') throw new Error('Hybrid execution is not enabled in this release. Choose real or emulated.');
    const body = {
      kind: input.suite ? 'validation' : 'commands', mode: input.mode, name: input.name,
      selector: mapCondition(input.selector), commands: input.commands, suite: input.suite,
      baselineRun: input.baselineRun,
      inventorySnapshot: input.inventorySnapshot,
      credentialRef: input.mode === 'real' ? 'env://LAB' : undefined,
    };
    const idempotencyKey = globalThis.crypto?.randomUUID?.() ?? `web-${Date.now()}`;
    return mapRun(await this.request<BackendRun>('/runs', {
      method: 'POST', headers: { 'Idempotency-Key': idempotencyKey }, body: JSON.stringify(body),
    }));
  };
  cancelRun = async (id: string): Promise<Run> => mapRun(await this.request<BackendRun>(`/runs/${id}/cancel`, { method: 'POST' }));

  getSuites = async (): Promise<ValidationSuite[]> => {
    const response = await this.request<Envelope<BackendSuite[]>>('/validation-suites');
    return arrayOrEmpty<BackendSuite>(response.items).map((suite) => ({
      id: suite.name, name: suite.name, description: suite.description, owner: 'not reported by API',
      platforms: suite.platforms, checks: suite.checks.length,
      commands: new Set(suite.checks.map((check) => check.command)).size,
      coverage: 100, trust: 'verified', revision: suite.version, lastOutcome: 'never',
      checkDefinitions: suite.checks.map((check) => ({ id: check.id, name: check.name ?? check.id, command: check.command, severity: check.severity })),
    }));
  };

  getRepositories = async (): Promise<Repository[]> => {
    const response = await this.request<Envelope<BackendRepository[]>>('/repositories');
    return arrayOrEmpty<BackendRepository>(response.items).map(mapRepository);
  };
  syncRepository = async (id: string): Promise<Repository> => mapRepository(await this.request<BackendRepository>(`/repositories/${id}/sync`, { method: 'POST' }));
  addRepository = async (input: Pick<Repository, 'name' | 'url' | 'branch' | 'kind'>): Promise<Repository> => {
    const kind = input.kind === 'validation-packs' ? 'validation' : input.kind === 'outputfsm-packs' ? 'outputfsm' : 'inventory';
    return mapRepository(await this.request<BackendRepository>('/repositories', { method: 'POST', body: JSON.stringify({ ...input, kind }) }));
  };

  getCommands = async (): Promise<CommandProfile[]> => {
    const response = await this.request<{ items: Record<PlatformId, string[]> | null }>('/commands');
    const grouped = new Map<string, PlatformId[]>();
    for (const [platform, commands] of Object.entries(response.items ?? {}) as Array<[PlatformId, string[]]>) {
      for (const command of commands) grouped.set(command, [...(grouped.get(command) ?? []), platform]);
    }
    return [...grouped].map(([command, platforms]) => ({ id: slug(command), command, label: command, category: command.split(' ')[1] ?? 'system', supportedPlatforms: platforms }));
  };
  getInventorySnapshots = async (): Promise<InventorySnapshot[]> => arrayOrEmpty<InventorySnapshot>((await this.request<Envelope<InventorySnapshot[]>>('/inventory-snapshots')).items);
  previewTargets = async (selector: ConditionGroup, inventorySnapshot?: string): Promise<TargetPreview> => {
    const value = await this.request<{ total: number; byPlatform: Partial<Record<PlatformId, number>>; sample: BackendDevice[]; truncated: boolean; inventorySnapshot: string; inventoryRevision: string }>('/devices/preview', { method: 'POST', body: JSON.stringify({ selector: mapCondition(selector), inventorySnapshot }) });
    return { ...value, sample: value.sample.map(mapDevice) };
  };
  getEmulatorDefinitions = async (): Promise<EmulatorDefinition[]> => arrayOrEmpty<EmulatorDefinition>((await this.request<Envelope<EmulatorDefinition[]>>('/emulator/definitions')).items);
  renderOutput = (definitionId: string, deviceId: string) => this.request<Awaited<ReturnType<OpenNvApi['renderOutput']>>>('/emulator/render', { method: 'POST', body: JSON.stringify({ definitionId, deviceId }) });
  status = async (): Promise<ApiStatus> => {
    const started = performance.now();
    const healthRoot = this.baseUrl.replace(/\/v1$/, '');
    let response: Response;
    try { response = await fetch(`${healthRoot}/healthz`, { headers: { Accept: 'application/json' } }); }
    catch (error) { if (error instanceof TypeError) throw new ApiNetworkError(error); throw error; }
    if (!response.ok) throw new Error(`Health check returned ${response.status}`);
    const health = await response.json() as { demoMode?: boolean };
    return { mode: health.demoMode ? 'demo' : 'live', baseUrl: this.baseUrl, latencyMs: Math.round(performance.now() - started), checkedAt: new Date().toISOString() };
  };
}

export class FallbackOpenNvApi implements OpenNvApi {
  private usingFallback = false;
  constructor(readonly primary: OpenNvApi, readonly fallback: OpenNvApi) {}
  private async call<T>(operation: (api: OpenNvApi) => Promise<T>): Promise<T> {
    if (this.usingFallback) return operation(this.fallback);
    try { return await operation(this.primary); }
    catch (error) {
      if (!(error instanceof ApiNetworkError)) throw error;
      this.usingFallback = true;
      return operation(this.fallback);
    }
  }
  getDashboard = () => this.call((api) => api.getDashboard());
  getDevices = () => this.call((api) => api.getDevices());
  getRuns = () => this.call((api) => api.getRuns());
  getRun = (id: string) => this.call((api) => api.getRun(id));
  getRunResults = (id: string, cursor?: string) => this.call((api) => api.getRunResults(id, cursor));
  getRunEvents = (id: string) => this.call((api) => api.getRunEvents(id));
  createRun = (input: CreateRunInput) => this.call((api) => api.createRun(input));
  cancelRun = (id: string) => this.call((api) => api.cancelRun(id));
  getSuites = () => this.call((api) => api.getSuites());
  getRepositories = () => this.call((api) => api.getRepositories());
  syncRepository = (id: string) => this.call((api) => api.syncRepository(id));
  addRepository = (input: Pick<Repository, 'name' | 'url' | 'branch' | 'kind'>) => this.call((api) => api.addRepository(input));
  getCommands = () => this.call((api) => api.getCommands());
  getInventorySnapshots = () => this.call((api) => api.getInventorySnapshots());
  previewTargets = (selector: ConditionGroup, inventorySnapshot?: string) => this.call((api) => api.previewTargets(selector, inventorySnapshot));
  getEmulatorDefinitions = () => this.call((api) => api.getEmulatorDefinitions());
  renderOutput = (definitionId: string, deviceId: string) => this.call((api) => api.renderOutput(definitionId, deviceId));
  status = () => this.usingFallback ? this.fallback.status() : this.call((api) => api.status());
}

function mapCondition(node: ConditionNode): Record<string, unknown> {
  if (node.kind === 'rule') {
    const operators: Record<string, string> = { is: 'eq', 'is not': 'ne', 'is one of': 'in', contains: 'contains', 'starts with': 'starts_with', exists: 'exists', 'greater than': 'gt' };
    const op = operators[node.operator] ?? node.operator;
    const value: unknown = op === 'exists' ? true : op === 'in' ? node.value.split(',').map((item) => item.trim()).filter(Boolean) : node.value;
    return { field: node.field, op, value };
  }
  const content: Record<string, unknown> = { [node.combinator === 'and' ? 'all' : 'any']: node.children.map(mapCondition) };
  return node.not ? { not: content } : content;
}

function mapRun(run: BackendRun): Run {
  const state = (['queued', 'running', 'completed', 'cancelled', 'cancelling', 'failed'].includes(run.state) ? run.state : 'failed') as RunState;
  return { id: run.id, name: run.name, type: run.kind === 'commands' ? 'command' : 'validation', mode: run.mode,
    state, targets: run.targetCount, tasks: run.taskCount, completed: run.completedCount,
    pass: run.passedCount, fail: run.failedCount, error: run.errorCount, unknown: run.unknownCount,
    unsupported: run.unsupportedCount, skipped: run.skippedCount,
    startedAt: run.startedAt ?? run.createdAt, finishedAt: run.finishedAt, actor: 'not reported by API',
    revision: Object.values(run.revisionLock ?? {}).join(' · ') || 'unlocked', commands: run.commands ?? [], suite: run.suite,
    baselineRun: run.baselineRun, inventorySnapshot: run.inventorySnapshot, revisionLock: run.revisionLock ?? {}, synthetic: false };
}
function mapDevice(device: BackendDevice): Device {
  return {
    id: device.id, name: device.name, managementIp: device.managementAddress,
    platform: device.platform, platformLabel: platformLabels[device.platform], role: device.role,
    site: device.site, region: String(device.customFields?.region ?? 'unassigned'),
    version: device.osVersion ?? 'not reported', image: device.imageFile ?? null,
    status: device.status === 'maintenance' || device.status === 'decommissioning' ? device.status : 'active',
    quality: device.imageFile ? 'clean' : 'warning', tags: device.tags ?? [],
  };
}
function mapRepository(repo: BackendRepository): Repository {
  const kind: Repository['kind'] = repo.kind === 'validation' ? 'validation-packs' : repo.kind === 'outputfsm' ? 'outputfsm-packs' : 'inventory';
  return { id: repo.id, name: repo.name, kind, url: repo.url, branch: repo.branch,
    revision: repo.revision || 'not synced', syncState: repo.state === 'synced' ? 'healthy' : repo.state === 'error' ? 'error' : 'syncing',
    lastSync: repo.lastSync ?? new Date(0).toISOString(), signed: false, resources: 0 };
}
function slug(value: string): string { return value.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, ''); }
function arrayOrEmpty<T>(value: T[] | null | undefined): T[] { return Array.isArray(value) ? value : []; }

export function createApiClient(): OpenNvApi {
  const baseUrl = import.meta.env.VITE_API_URL?.replace(/\/$/, '');
  const fallbackEnabled = import.meta.env.VITE_DEMO_FALLBACK === 'true';
  const mock = new MockOpenNvApi();
  if (!baseUrl) return mock;
  const http = new HttpOpenNvApi(baseUrl, import.meta.env.VITE_API_TOKEN || undefined);
  return fallbackEnabled ? new FallbackOpenNvApi(http, mock) : http;
}

export const api = createApiClient();
