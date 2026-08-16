export type PlatformId =
  | 'cisco_ios'
  | 'cisco_iosxe'
  | 'cisco_nxos'
  | 'arista_eos'
  | 'cisco_iosxr'
  | 'juniper_junos'
  | 'f5_tmos'
  | 'citrix_adc';

export type RunMode = 'real' | 'emulated' | 'hybrid';
export type RunState = 'queued' | 'running' | 'completed' | 'cancelled' | 'cancelling' | 'failed';
export type Outcome = 'pass' | 'fail' | 'error' | 'unknown' | 'unsupported' | 'skipped';

export interface Device {
  id: string;
  name: string;
  managementIp: string;
  platform: PlatformId;
  platformLabel: string;
  role: string;
  site: string;
  region: string;
  version: string;
  image: string | null;
  status: 'active' | 'maintenance' | 'decommissioning';
  execution?: 'supported' | 'partial' | 'raw-only' | 'unsupported';
  quality: 'clean' | 'warning';
  tags: string[];
  lastSeen?: string;
}

export interface Run {
  id: string;
  name: string;
  type: 'command' | 'validation';
  mode: RunMode;
  state: RunState;
  targets: number;
  tasks: number;
  completed: number;
  pass: number;
  fail: number;
  error: number;
  unknown: number;
  unsupported: number;
  skipped: number;
  startedAt: string;
  finishedAt?: string;
  actor: string;
  revision: string;
  commands: string[];
  suite?: string;
  baselineRun?: string;
  inventorySnapshot: string;
  revisionLock: Record<string, string>;
  synthetic: boolean;
}

export interface TaskResult {
  runId: string;
  taskId: string;
  deviceId: string;
  deviceName: string;
  platform: PlatformId;
  command: string;
  state: 'succeeded' | 'failed' | 'unsupported' | 'cancelled';
  output?: string;
  parsed?: Record<string, unknown>;
  baseline?: Record<string, unknown>;
  error?: { code: string; message: string; retryable: boolean };
  startedAt: string;
  finishedAt: string;
  attempt: number;
  backend: string;
  synthetic: boolean;
  validation?: { checkId: string; state: 'passed' | 'failed' | 'error' | 'unknown'; message: string; severity: string; expected?: unknown; actual?: unknown };
}

export interface ResultPage {
  items: TaskResult[];
  total: number;
  nextCursor: string | null;
}

export interface InventorySnapshot {
  id: string;
  source: string;
  revision: string;
  deviceCount: number;
  quality: string;
  createdAt: string;
}

export interface TargetPreview {
  total: number;
  byPlatform: Partial<Record<PlatformId, number>>;
  sample: Device[];
  truncated: boolean;
  inventorySnapshot: string;
  inventoryRevision: string;
}

export interface ValidationSuite {
  id: string;
  name: string;
  description: string;
  owner: string;
  platforms: PlatformId[];
  checks: number;
  commands: number;
  coverage: number;
  trust: 'verified' | 'warning' | 'draft';
  revision: string;
  lastOutcome: Outcome | 'never';
  lastRunAt?: string;
  checkDefinitions?: Array<{ id: string; name: string; command: string; severity?: string }>;
}

export interface Repository {
  id: string;
  name: string;
  kind: 'validation-packs' | 'outputfsm-packs' | 'inventory' | 'contracts';
  url: string;
  branch: string;
  revision: string;
  syncState: 'healthy' | 'syncing' | 'error';
  lastSync: string;
  signed: boolean;
  resources: number;
}

export interface DashboardSummary {
  activeRuns: number;
  queuedTasks: number;
  validationFailures: number;
  inventoryDevices: number;
  inventoryAgeHours: number;
  parserCoverage: number;
  cellUtilization: number | null;
  dailyOutcomes: Array<{ date: string; pass: number; fail: number; error: number; unknown: number }>;
}

export interface CommandProfile {
  id: string;
  command: string;
  label: string;
  category: string;
  supportedPlatforms: PlatformId[];
}

export interface EmulatorDefinition {
  id: string;
  platform: PlatformId;
  command: string;
  revision: string;
  template: string;
  yaml: string;
  processor: string;
  fixtures: Array<{ name: string; state: 'pass' | 'fail'; note: string }>;
}

export interface EventRecord {
  at: string;
  kind: string;
  message: string;
  severity: 'info' | 'success' | 'warning' | 'error';
  synthetic?: boolean;
}

export interface ConditionRule {
  id: string;
  kind: 'rule';
  field: string;
  operator: string;
  value: string;
}

export interface ConditionGroup {
  id: string;
  kind: 'group';
  combinator: 'and' | 'or';
  not?: boolean;
  children: ConditionNode[];
}

export type ConditionNode = ConditionRule | ConditionGroup;

export interface CreateRunInput {
  name: string;
  mode: RunMode;
  commands: string[];
  selector: ConditionGroup;
  targetEstimate: number;
  suite?: string;
  baselineRun?: string;
  inventorySnapshot?: string;
}

export interface ApiStatus {
  mode: 'live' | 'demo';
  baseUrl: string | null;
  latencyMs: number;
  checkedAt: string;
}

export interface OpenNvApi {
  getDashboard(): Promise<DashboardSummary>;
  getDevices(): Promise<Device[]>;
  getRuns(): Promise<Run[]>;
  getRun(id: string): Promise<Run>;
  getRunResults(id: string, cursor?: string): Promise<ResultPage>;
  getRunEvents(id: string): Promise<EventRecord[]>;
  createRun(input: CreateRunInput): Promise<Run>;
  cancelRun(id: string): Promise<Run>;
  getSuites(): Promise<ValidationSuite[]>;
  getRepositories(): Promise<Repository[]>;
  syncRepository(id: string): Promise<Repository>;
  addRepository(input: Pick<Repository, 'name' | 'url' | 'branch' | 'kind'>): Promise<Repository>;
  getCommands(): Promise<CommandProfile[]>;
  getInventorySnapshots(): Promise<InventorySnapshot[]>;
  previewTargets(selector: ConditionGroup, inventorySnapshot?: string): Promise<TargetPreview>;
  getEmulatorDefinitions(): Promise<EmulatorDefinition[]>;
  renderOutput(definitionId: string, deviceId: string): Promise<{ output: string; bytes: number; bindings: Record<string, string> }>;
  status(): Promise<ApiStatus>;
}
