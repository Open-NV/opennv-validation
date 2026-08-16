import type {
  CommandProfile,
  ConditionNode,
  CreateRunInput,
  DashboardSummary,
  Device,
  EmulatorDefinition,
  EventRecord,
  OpenNvApi,
  PlatformId,
  Repository,
  Run,
  TaskResult,
  ValidationSuite,
} from './types';

const wait = (ms = 120) => new Promise((resolve) => setTimeout(resolve, ms));

function incrementDeviceName(baseName: string, offset: number): string {
  if (offset === 0) return baseName;
  const match = baseName.match(/^(.*?)(\d+)$/);
  if (!match) return `${baseName}-${offset + 1}`;
  return `${match[1]}${String(Number(match[2]) + offset).padStart(match[2].length, '0')}`;
}

const platformMeta: Array<[PlatformId, string, string, string, string, string, string]> = [
  ['cisco_ios', 'Cisco IOS', 'austin-access-01', '10.10.1.11', '15.8(3)M9', 'Access', 'Austin CAMPUS'],
  ['cisco_iosxe', 'Cisco IOS XE', 'chi-core-01', '10.10.2.11', '17.09.05', 'Core', 'Chicago DC1'],
  ['cisco_nxos', 'Cisco NX-OS', 'nyc-leaf-117', '10.30.7.117', '10.4(3)', 'Leaf', 'New York DC1'],
  ['arista_eos', 'Arista EOS', 'dfw-spine-02', '10.20.4.22', '4.33.4M', 'Spine', 'Dallas DC2'],
  ['cisco_iosxr', 'Cisco IOS XR', 'sea-pe-04', '10.38.2.4', '7.11.2', 'Provider Edge', 'Seattle POP1'],
  ['juniper_junos', 'Juniper Junos', 'lon-edge-08', '10.44.1.8', '23.4R2', 'Edge', 'London DC3'],
  ['f5_tmos', 'F5 BIG-IP TMOS', 'sjc-ltm-14', '10.50.3.14', '17.1.1', 'Load Balancer', 'San Jose DC1'],
  ['citrix_adc', 'Citrix ADC', 'ams-adc-03', '10.61.2.203', '14.1-25.53', 'Load Balancer', 'Amsterdam DC5'],
];

export const demoDevices: Device[] = platformMeta.flatMap(([platform, platformLabel, baseName, ip, version, role, site], platformIndex) =>
  Array.from({ length: 3 }, (_, index) => ({
    id: `${platform}-${index + 1}`,
    name: incrementDeviceName(baseName, index),
    managementIp: ip.replace(/\d+$/, String(Number(ip.split('.').at(-1)) + index)),
    platform,
    platformLabel,
    role,
    site,
    region: platformIndex < 5 ? 'AMER' : platformIndex === 5 || platformIndex === 7 ? 'EMEA' : 'AMER-WEST',
    version,
    image: platform === 'f5_tmos' && index === 2 ? null : `${platform}-${version}.img`,
    status: index === 2 && platformIndex % 3 === 0 ? 'maintenance' : 'active',
    execution: platform === 'citrix_adc' && index === 2 ? 'partial' : 'supported',
    quality: platform === 'f5_tmos' && index === 2 ? 'warning' : 'clean',
    tags: [role.toLowerCase().replaceAll(' ', '-'), index === 0 ? 'critical' : 'standard'],
    lastSeen: new Date(Date.now() - index * 14 * 60_000).toISOString(),
  })),
);

export const demoRuns: Run[] = [
  {
    id: 'run_01K2N14PBQ', name: '[Demo] Global core health', type: 'command', mode: 'emulated', state: 'running',
    targets: 100000, tasks: 500000, completed: 327840, pass: 307014, fail: 12906, error: 4811, unknown: 1729,
    unsupported: 1080, skipped: 300, startedAt: '2026-08-16T14:36:52Z', actor: 'typed demo adapter', revision: 'demo catalog', synthetic: true,
    commands: ['show version', 'show ip interface brief', 'show interfaces counters errors', 'show environment all', 'show ntp status'], inventorySnapshot: 'demo-v1', revisionLock: { inventory: 'sha256:demo', outputfsm: 'demo' },
  },
  {
    id: 'run_01K2MZ8R7H', name: '[Demo] Campus pre-change readiness', type: 'validation', mode: 'emulated', state: 'completed',
    targets: 1240, tasks: 22320, completed: 22320, pass: 21610, fail: 498, error: 82, unknown: 130, unsupported: 0, skipped: 0,
    startedAt: '2026-08-15T22:19:00Z', finishedAt: '2026-08-15T22:27:41Z', actor: 'typed demo adapter', revision: 'demo catalog', synthetic: true,
    suite: 'Campus Readiness', commands: ['show version', 'show ip interface brief', 'show ntp status'], inventorySnapshot: 'demo-v1', revisionLock: { inventory: 'sha256:demo', validation: 'demo' },
  },
  {
    id: 'run_01K2KS2M3C', name: '[Demo] Load balancer pool audit', type: 'validation', mode: 'emulated', state: 'completed',
    targets: 980, tasks: 7840, completed: 7840, pass: 7421, fail: 305, error: 64, unknown: 38, unsupported: 12, skipped: 0,
    startedAt: '2026-08-14T08:00:00Z', finishedAt: '2026-08-14T08:11:19Z', actor: 'typed demo adapter', revision: 'demo catalog', synthetic: true,
    suite: 'ADC Service Integrity', commands: ['show ltm pool', 'show ltm virtual', 'show lb vserver'], inventorySnapshot: 'demo-v1', revisionLock: { inventory: 'sha256:demo', validation: 'demo' },
  },
  {
    id: 'run_01K2H88XN2', name: '[Demo] DC fabric baseline', type: 'validation', mode: 'emulated', state: 'completed',
    targets: 18800, tasks: 78960, completed: 78960, pass: 77110, fail: 1120, error: 420, unknown: 270, unsupported: 40, skipped: 0,
    startedAt: '2026-08-13T04:00:00Z', finishedAt: '2026-08-13T04:44:10Z', actor: 'typed demo adapter', revision: 'demo catalog', synthetic: true,
    suite: 'DC Fabric Baseline', commands: ['show bgp summary', 'show nve peers', 'show interfaces status'], inventorySnapshot: 'demo-v1', revisionLock: { inventory: 'sha256:demo', validation: 'demo' },
  },
];

export const demoSuites: ValidationSuite[] = [
  { id: 'campus', name: 'Campus Readiness', description: 'Pre/post-change readiness for campus core and distribution.', owner: 'Campus Network Engineering', platforms: ['cisco_ios', 'cisco_iosxe', 'cisco_nxos', 'arista_eos'], checks: 20, commands: 12, coverage: 96, trust: 'verified', revision: 'v1.0.0@4d87a1c', lastOutcome: 'fail', lastRunAt: '2026-08-15T22:27:41Z' },
  { id: 'fabric', name: 'DC Fabric Baseline', description: 'Leaf/spine invariants for BGP, EVPN, VXLAN, MTU, and uplinks.', owner: 'DC Network Engineering', platforms: ['cisco_nxos', 'arista_eos'], checks: 24, commands: 20, coverage: 98, trust: 'verified', revision: 'v2.4.1@81b49a0', lastOutcome: 'pass', lastRunAt: '2026-08-13T04:44:10Z' },
  { id: 'wan', name: 'WAN Edge Integrity', description: 'BGP peers, route counts, QoS policy, interfaces, and reachability.', owner: 'WAN Engineering', platforms: ['cisco_iosxe', 'cisco_iosxr', 'juniper_junos'], checks: 22, commands: 18, coverage: 94, trust: 'verified', revision: 'v1.7.3@9e1c3ba', lastOutcome: 'pass', lastRunAt: '2026-08-15T02:13:07Z' },
  { id: 'adc', name: 'ADC Service Integrity', description: 'Virtual servers, pools, members, certificates, and HA state.', owner: 'Application Delivery', platforms: ['f5_tmos', 'citrix_adc'], checks: 20, commands: 20, coverage: 91, trust: 'warning', revision: 'v0.8.2@fd09bc1', lastOutcome: 'fail', lastRunAt: '2026-08-14T08:11:19Z' },
  { id: 'security', name: 'Edge Certificate & AAA Audit', description: 'Certificate expiry, AAA reachability, and fallback posture.', owner: 'Security Engineering', platforms: platformMeta.map(([id]) => id), checks: 20, commands: 11, coverage: 100, trust: 'verified', revision: 'v1.2.0@31dd890', lastOutcome: 'pass', lastRunAt: '2026-08-15T04:21:33Z' },
  { id: 'qos', name: 'QoS Drift Detection', description: 'Queue and shaper conformance with bounded before/after deltas.', owner: 'Network Reliability', platforms: ['cisco_ios', 'cisco_iosxe', 'cisco_iosxr', 'juniper_junos'], checks: 20, commands: 14, coverage: 68, trust: 'draft', revision: 'feature/qos@b3e91d0', lastOutcome: 'never' },
];

export const demoRepositories: Repository[] = [
  { id: 'validation', name: 'open-nv/validation-packs', kind: 'validation-packs', url: 'https://github.com/open-nv/validation-packs.git', branch: 'main', revision: '4d87a1c', syncState: 'healthy', lastSync: '2026-08-16T15:25:00Z', signed: true, resources: 160 },
  { id: 'outputfsm', name: 'open-nv/outputfsm-packs', kind: 'outputfsm-packs', url: 'https://github.com/open-nv/outputfsm-packs.git', branch: 'main', revision: 'f9102ed', syncState: 'healthy', lastSync: '2026-08-16T15:24:00Z', signed: true, resources: 160 },
  { id: 'contracts', name: 'open-nv/opennv-contracts', kind: 'contracts', url: 'https://github.com/open-nv/opennv-contracts.git', branch: 'main', revision: '0a3bf82', syncState: 'healthy', lastSync: '2026-08-16T15:23:00Z', signed: true, resources: 18 },
  { id: 'inventory', name: 'network-engineering/inventory-config', kind: 'inventory', url: 'https://github.com/example/inventory-config.git', branch: 'production', revision: '71c490d', syncState: 'error', lastSync: '2026-08-16T12:04:00Z', signed: false, resources: 3 },
];

const commonCommands: Array<[string, string, string]> = [
  ['show-version', 'show version', 'System'], ['interfaces-brief', 'show interfaces brief', 'Interfaces'],
  ['interfaces-errors', 'show interfaces counters errors', 'Interfaces'], ['route-summary', 'show route summary', 'Routing'],
  ['bgp-summary', 'show bgp summary', 'Routing'], ['lldp-neighbors', 'show lldp neighbors', 'Topology'],
  ['ntp-status', 'show ntp status', 'Services'], ['environment', 'show environment', 'Hardware'],
  ['inventory', 'show inventory', 'Hardware'], ['logging', 'show logging', 'Operations'],
  ['cpu', 'show processes cpu', 'Performance'], ['memory', 'show processes memory', 'Performance'],
];

export const demoCommands: CommandProfile[] = commonCommands.map(([id, command, category]) => ({
  id, command, label: command, category, supportedPlatforms: platformMeta.map(([platform]) => platform),
}));

const outputTemplates: Record<PlatformId, string> = {
  cisco_ios: 'Cisco IOS Software, Version {{version}}\n{{hostname}} uptime is {{uptime}}\nSystem image file is "{{image_file}}"',
  cisco_iosxe: 'Cisco IOS XE Software, Version {{version}}\n{{hostname}} uptime is {{uptime}}\nSystem image file is "{{image_file}}"',
  cisco_nxos: 'Cisco Nexus Operating System (NX-OS) Software\nNXOS: version {{version}}\nNXOS image file is: bootflash:///{{image_file}}',
  arista_eos: 'Arista DCS-7280\nSoftware image version: {{version}}\nUptime: {{uptime}}\nImage: flash:/{{image_file}}',
  cisco_iosxr: 'Cisco IOS XR Software, Version {{version}}\nSystem uptime is {{uptime}}\nWorking image: {{image_file}}',
  juniper_junos: 'Hostname: {{hostname}}\nModel: mx480\nJunos: {{version}}\nJUNOS image: {{image_file}}',
  f5_tmos: 'Sys::Version\nMain Package\n  Product BIG-IP\n  Version {{version}}\n  Build {{build}}',
  citrix_adc: 'NetScaler NS14.1: Build {{version}}, Date: Aug 16 2026\nSystem name: {{hostname}}\nUptime: {{uptime}}',
};

export const demoDefinitions: EmulatorDefinition[] = platformMeta.map(([platform, label]) => ({
  id: `${platform}-show-version`, platform, command: 'show version', revision: 'main@f9102ed',
  template: outputTemplates[platform],
  yaml: `api_version: outputfsm.opennv.io/v1\nkind: OutputDefinition\nmetadata:\n  name: ${platform}-show-version\nspec:\n  platform: ${platform}\n  command: show version\n  bindings:\n    hostname: device.name\n    version: device.software_version\n    image_file: device.software_image\n    uptime: derive.uptime\n  missing: error`,
  processor: `def process(device):\n    return {\n      "hostname": device["name"],\n      "version": device["version"],\n      "image_file": device.get("image") or fail("image is required"),\n      "uptime": duration(device.get("uptime_seconds", 18518400)),\n      "build": device.get("build", "0.0.1")\n    }`,
  fixtures: [
    { name: `${label.toLowerCase().replaceAll(' ', '-')}/basic.yaml`, state: 'pass', note: 'Renders and round-trips through the parser.' },
    { name: `${label.toLowerCase().replaceAll(' ', '-')}/missing-image.yaml`, state: platform === 'f5_tmos' ? 'fail' : 'pass', note: platform === 'f5_tmos' ? 'Required image binding is intentionally absent.' : 'Optional platform field handled.' },
  ],
}));

let runs = [...demoRuns];
let repositories = [...demoRepositories];

export class MockOpenNvApi implements OpenNvApi {
  async getDashboard(): Promise<DashboardSummary> {
    await wait();
    return {
      activeRuns: runs.filter((run) => run.state === 'running').length,
      queuedTasks: 164030, validationFailures: 2602, inventoryDevices: 100000, inventoryAgeHours: 18,
      parserCoverage: 96.8, cellUtilization: 73,
      dailyOutcomes: Array.from({ length: 14 }, (_, index) => ({ date: `Aug ${String(index + 3).padStart(2, '0')}`, pass: 92 + (index % 5), fail: 2 + (index % 3), error: 1 + (index % 2), unknown: index % 2 })),
    };
  }

  async getDevices() { await wait(); return [...demoDevices]; }
  async getRuns() { await wait(); return [...runs]; }
  async getRun(id: string) { await wait(); const run = runs.find((item) => item.id === id); if (!run) throw new Error(`Run ${id} not found`); return { ...run }; }
  async getRunResults(id: string) {
    await wait();
    const run = await this.getRun(id);
    const items: TaskResult[] = demoDevices.slice(0, 8).map((device, index) => {
      const command = run.commands[index % Math.max(run.commands.length, 1)] ?? 'show version';
      const startedAt = run.startedAt;
      const state = index === 3 ? 'failed' as const : 'succeeded' as const;
      return { runId: id, taskId: `${id}-${device.id}-${index}`, deviceId: device.id, deviceName: device.name, platform: device.platform, command, state,
        output: state === 'succeeded' ? `${device.platformLabel} synthetic demo output\nHostname: ${device.name}\nVersion: ${device.version}` : undefined,
        parsed: state === 'succeeded' ? { hostname: device.name, version: device.version } : undefined,
        error: state === 'failed' ? { code: 'DEMO_TRANSPORT', message: 'Synthetic demo transport failure', retryable: true } : undefined,
        startedAt, finishedAt: run.finishedAt ?? new Date().toISOString(), attempt: 1, backend: 'mock-demo', synthetic: true,
        validation: run.type === 'validation' ? { checkId: `demo-check-${index + 1}`, state: index === 0 ? 'failed' : 'passed', message: index === 0 ? 'Synthetic demo assertion failed' : 'Synthetic demo assertion passed', severity: 'warning', expected: 'approved', actual: index === 0 ? 'unapproved' : 'approved' } : undefined };
    });
    return { items, total: items.length, nextCursor: null };
  }
  async getRunEvents(id: string): Promise<EventRecord[]> {
    await wait();
    const run = runs.find((item) => item.id === id);
    const submittedAt = run?.startedAt ?? '2026-08-16T14:36:52Z';
    return [
      { at: submittedAt, kind: 'demo', message: 'Synthetic demo event generated in memory; no production operation or persisted event is implied.', severity: 'info', synthetic: true },
      { at: submittedAt, kind: 'catalog', message: 'The typed demo adapter attached local sample catalog metadata.', severity: 'info', synthetic: true },
    ];
  }
  async createRun(input: CreateRunInput) {
    await wait(350);
    if (input.mode !== 'emulated') throw new Error('Synthetic demo mode permits emulated runs only; no real devices were contacted.');
    const run: Run = { id: `run_${Date.now().toString(36).toUpperCase()}`, name: `[Demo] ${input.name}`, type: input.suite ? 'validation' : 'command', mode: input.mode, state: 'queued', targets: input.targetEstimate, tasks: input.targetEstimate * Math.max(input.commands.length, 1), completed: 0, pass: 0, fail: 0, error: 0, unknown: 0, unsupported: 0, skipped: 0, startedAt: new Date().toISOString(), actor: 'typed demo adapter', revision: 'demo catalog', commands: input.commands, suite: input.suite, baselineRun: input.baselineRun, inventorySnapshot: input.inventorySnapshot ?? 'demo-v1', revisionLock: { inventory: 'sha256:demo', outputfsm: 'demo', ...(input.baselineRun ? { baselineRun: input.baselineRun } : {}) }, synthetic: true };
    runs = [run, ...runs];
    return run;
  }
  async cancelRun(id: string) { await wait(); const run = await this.getRun(id); const cancelled = { ...run, state: 'cancelled' as const, finishedAt: new Date().toISOString() }; runs = runs.map((item) => item.id === id ? cancelled : item); return cancelled; }
  async getSuites() { await wait(); return [...demoSuites]; }
  async getRepositories() { await wait(); return [...repositories]; }
  async syncRepository(id: string) { await wait(500); const repo = repositories.find((item) => item.id === id); if (!repo) throw new Error('Repository not found'); const synced = { ...repo, syncState: 'healthy' as const, lastSync: new Date().toISOString(), revision: Math.random().toString(16).slice(2, 9) }; repositories = repositories.map((item) => item.id === id ? synced : item); return synced; }
  async addRepository(input: Pick<Repository, 'name' | 'url' | 'branch' | 'kind'>) { await wait(300); const repo: Repository = { ...input, id: `repo-${Date.now()}`, revision: 'pending', syncState: 'syncing', lastSync: new Date().toISOString(), signed: false, resources: 0 }; repositories = [...repositories, repo]; return repo; }
  async getCommands() { await wait(); return [...demoCommands]; }
  async getInventorySnapshots() { await wait(); return [{ id: 'demo-v1', source: 'Synthetic demo inventory', revision: 'sha256:demo', deviceCount: demoDevices.length, quality: 'synthetic', createdAt: new Date(Date.now() - 60 * 60_000).toISOString() }]; }
  async previewTargets(selector: Extract<ConditionNode, { kind: 'group' }>, inventorySnapshot = 'demo-v1') {
    await wait();
    const matching = demoDevices.filter((device) => matchesSelector(selector, device));
    const byPlatform = matching.reduce<Partial<Record<PlatformId, number>>>((counts, device) => ({ ...counts, [device.platform]: (counts[device.platform] ?? 0) + 1 }), {});
    return { total: matching.length, byPlatform, sample: matching.slice(0, 100), truncated: matching.length > 100, inventorySnapshot, inventoryRevision: 'sha256:demo' };
  }
  async getEmulatorDefinitions() { await wait(); return [...demoDefinitions]; }
  async renderOutput(definitionId: string, deviceId: string) {
    await wait(220);
    const definition = demoDefinitions.find((item) => item.id === definitionId);
    const device = demoDevices.find((item) => item.id === deviceId);
    if (!definition || !device) throw new Error('Definition or device not found');
    if (!device.image) throw new Error('RENDER_FAILED: required binding device.software_image is null');
    const bindings = { hostname: device.name, version: device.version, image_file: device.image ?? '', uptime: '214 days, 6 hours', build: '0.0.1' };
    const output = Object.entries(bindings).reduce((text, [key, value]) => text.replaceAll(`{{${key}}}`, value), definition.template);
    return { output, bytes: new TextEncoder().encode(output).byteLength, bindings };
  }
  async status() { await wait(60); return { mode: 'demo' as const, baseUrl: null, latencyMs: 60, checkedAt: new Date().toISOString() }; }
}

function matchesSelector(node: ConditionNode, device: Device): boolean {
  if (node.kind === 'group') {
    const matched = node.combinator === 'and' ? node.children.every((child) => matchesSelector(child, device)) : node.children.some((child) => matchesSelector(child, device));
    return node.not ? !matched : matched;
  }
  const raw = (device as unknown as Record<string, unknown>)[node.field];
  const actual = String(raw ?? '').toLowerCase();
  const expected = node.value.toLowerCase();
  if (node.operator === 'is') return actual === expected;
  if (node.operator === 'is not') return actual !== expected;
  if (node.operator === 'contains') return actual.includes(expected);
  if (node.operator === 'starts with') return actual.startsWith(expected);
  if (node.operator === 'exists') return raw !== undefined && raw !== null && raw !== '';
  if (node.operator === 'is one of') return node.value.split(',').map((value) => value.trim().toLowerCase()).includes(actual);
  return false;
}
