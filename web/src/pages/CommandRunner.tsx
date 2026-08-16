import { AlertTriangle, ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Check, CheckCircle2, Command, Cpu, Network, Search, ShieldCheck, X } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import type { CommandProfile, ConditionGroup, PlatformId, RunMode, TargetPreview } from '../api/types';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { ConditionBuilder } from '../components/ConditionBuilder';
import { defaultSelector, summarizeCondition } from '../components/conditionModel';
import { EmptyState, ErrorState, LoadingState } from '../components/StatePanel';
import { Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

const steps = [
  ['Targets', 'snapshot + selector'], ['Commands', 'ordered collection'], ['Execution', 'real or emulated'], ['Review', 'resolved impact'],
];

const platformOptions: Array<[PlatformId, string]> = [
  ['cisco_ios', 'Cisco IOS'], ['cisco_iosxe', 'Cisco IOS XE'], ['cisco_nxos', 'Cisco NX-OS'],
  ['cisco_iosxr', 'Cisco IOS XR'], ['arista_eos', 'Arista EOS'], ['juniper_junos', 'Juniper Junos'],
  ['f5_tmos', 'F5 BIG-IP TMOS'], ['citrix_adc', 'Citrix ADC / NetScaler'],
];

export function CommandRunner() {
  const navigate = useNavigate();
  const location = useLocation();
  const handedOffNames = ((location.state as { targetDeviceNames?: unknown } | null)?.targetDeviceNames);
  const initialDeviceNames = Array.isArray(handedOffNames)
    ? [...new Set(handedOffNames.filter((name): name is string => typeof name === 'string' && name.trim().length > 0))].slice(0, 1000)
    : [];
  const commandsResource = useResource(() => api.getCommands());
  const snapshotsResource = useResource(() => api.getInventorySnapshots());
  const statusResource = useResource(() => api.status());
  const [step, setStep] = useState(1);
  const [selector, setSelector] = useState<ConditionGroup>(() => initialDeviceNames.length ? {
    id: 'inventory-selection', kind: 'group', combinator: 'and', children: [
      { id: 'selected-device-names', kind: 'rule', field: 'name', operator: 'is one of', value: initialDeviceNames.join(',') },
    ],
  } : defaultSelector);
  const [snapshotId, setSnapshotId] = useState('');
  const [preview, setPreview] = useState<TargetPreview | null>(null);
  const [previewError, setPreviewError] = useState<Error | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [selectedCommands, setSelectedCommands] = useState<string[]>(['show-version']);
  const [commandQuery, setCommandQuery] = useState('');
  const [commandPlatform, setCommandPlatform] = useState<PlatformId | 'all'>('all');
  const [mode, setMode] = useState<RunMode>('emulated');
  const [name, setName] = useState('Manual network health collection');
  const [confirmed, setConfirmed] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<Error | null>(null);
  const commands = useMemo(() => commandsResource.data ?? [], [commandsResource.data]);
  const snapshots = useMemo(() => snapshotsResource.data ?? [], [snapshotsResource.data]);
  const selected = useMemo(() => selectedCommands.map((id) => commands.find((command) => command.id === id)).filter((command): command is CommandProfile => Boolean(command)), [commands, selectedCommands]);
  const visibleCommands = useMemo(() => commands.filter((command) => {
    const matchesPlatform = commandPlatform === 'all' || command.supportedPlatforms.includes(commandPlatform);
    const needle = commandQuery.trim().toLowerCase();
    return matchesPlatform && (!needle || `${command.command} ${command.label} ${command.category}`.toLowerCase().includes(needle));
  }), [commandPlatform, commandQuery, commands]);
  const resolvedPlatforms = useMemo(() => (Object.entries(preview?.byPlatform ?? {}) as Array<[PlatformId, number]>).filter(([, count]) => count > 0).map(([platform]) => platform), [preview?.byPlatform]);
  const targetEstimate = preview?.total ?? 0;
  const realModeUnavailable = !statusResource.data || statusResource.data.mode === 'demo';
  const compatibilityText = (command: CommandProfile) => {
    if (!resolvedPlatforms.length) return 'Resolved target platforms unavailable';
    const missing = resolvedPlatforms.filter((platform) => !command.supportedPlatforms.includes(platform));
    return missing.length
      ? `Catalog not advertised for ${missing.join(', ')}`
      : `Catalog advertised for all ${resolvedPlatforms.length} resolved target platform${resolvedPlatforms.length === 1 ? '' : 's'}`;
  };

  useEffect(() => {
    if (!snapshotId && snapshots.length) setSnapshotId(snapshots[0].id);
  }, [snapshotId, snapshots]);
  useEffect(() => {
    if (!snapshotId) return;
    let active = true;
    const timer = window.setTimeout(() => {
      setPreviewing(true); setPreviewError(null);
      api.previewTargets(selector, snapshotId).then((value) => { if (active) setPreview(value); }).catch((reason) => { if (active) setPreviewError(reason instanceof Error ? reason : new Error(String(reason))); }).finally(() => { if (active) setPreviewing(false); });
    }, 180);
    return () => { active = false; window.clearTimeout(timer); };
  }, [selector, snapshotId]);

  const toggleCommand = (id: string) => setSelectedCommands((current) => current.includes(id) ? current.filter((value) => value !== id) : [...current, id]);
  const move = (index: number, direction: -1 | 1) => setSelectedCommands((current) => { const next = [...current]; const target = index + direction; if (target < 0 || target >= next.length) return next; [next[index], next[target]] = [next[target], next[index]]; return next; });
  const submit = async () => {
    setSubmitting(true); setSubmitError(null);
    try {
      const run = await api.createRun({ name, mode, selector, targetEstimate, commands: selected.map((command) => command.command), inventorySnapshot: snapshotId });
      navigate(`/runs/${run.id}`);
    } catch (reason) { setSubmitError(reason instanceof Error ? reason : new Error(String(reason))); setSubmitting(false); }
  };

  if (commandsResource.loading || snapshotsResource.loading) return <div className="page"><LoadingState label="Resolving command capabilities and immutable inventory…" /></div>;
  const resourceError = commandsResource.error ?? snapshotsResource.error;
  if (resourceError) return <div className="page"><ErrorState error={resourceError} onRetry={() => { commandsResource.reload(); snapshotsResource.reload(); }} /></div>;
  const snapshot = snapshots.find((item) => item.id === snapshotId);
  return <div className="page command-page">
    <div className="page-heading"><div><h1>Command Runner</h1><p>Submit cataloged read-only commands against a pinned inventory snapshot.</p></div><span className="trust-statement"><ShieldCheck size={15} />Catalog admission enforced</span></div>
    <ol className="stepper" aria-label="Command run steps">{steps.map(([label, sub], index) => { const value = index + 1; return <li key={label}><button className={`${value === step ? 'is-current' : ''}${value < step ? ' is-complete' : ''}`} aria-current={value === step ? 'step' : undefined} onClick={() => setStep(value)}><span>{value < step ? <Check size={13} /> : value}</span><strong>{label}</strong><small>{sub}</small></button></li>; })}</ol>

    {step === 1 && <div className="split-layout"><div className="stack"><Blueprint className="snapshot-card"><div><span>Inventory snapshot</span><div><code>{snapshot?.id ?? 'none available'}</code><Status tone={snapshot ? 'healthy' : 'error'}>{snapshot?.quality ?? 'unavailable'}</Status></div><small>{snapshot ? `${snapshot.source} · ${snapshot.deviceCount.toLocaleString()} devices · ${new Date(snapshot.createdAt).toLocaleString()}` : 'Create or sync an inventory snapshot before submitting a run.'}</small></div><label><span className="sr-only">Inventory snapshot</span><select className="input" value={snapshotId} onChange={(event) => setSnapshotId(event.target.value)}>{snapshots.map((item) => <option key={item.id} value={item.id}>{item.id} · {item.source}</option>)}</select></label></Blueprint><section className="panel condition-panel"><div className="panel-heading"><div><h2>Target selector</h2><small>Build nested ALL/ANY/NOT conditions. Preview and execution resolve against the selected immutable snapshot.</small></div></div><ConditionBuilder value={selector} onChange={setSelector} /></section></div><Blueprint className="sticky-summary"><span className="eyebrow">Resolved targets</span><strong className="hero-number">{previewing ? '…' : targetEstimate.toLocaleString()}</strong><small>against {preview?.inventorySnapshot ?? snapshotId}</small>{previewError && <div className="error-callout">{previewError.message}</div>}<div className="platform-breakdown">{Object.entries(preview?.byPlatform ?? {}).map(([platform, count]) => <div key={platform}><span>{platform}</span><b>{Number(count).toLocaleString()}</b></div>)}</div>{preview?.truncated && <p className="tiny-note">The API returned a bounded sample; the total above is authoritative.</p>}<button className="btn btn-primary btn-block" disabled={!snapshotId || previewing || Boolean(previewError) || targetEstimate === 0} onClick={() => setStep(2)}>Continue to commands <ArrowRight size={14} /></button></Blueprint></div>}

    {step === 2 && <div className="split-layout"><section className="panel command-catalog"><div className="panel-heading"><div><h2>Command catalog</h2><small>Only commands advertised by the active OutputFSM catalog are selectable.</small></div><span>{selected.length} selected</span></div><div className="toolbar command-filter-toolbar"><label className="search-field"><Search size={14} /><input aria-label="Search command catalog" placeholder="Search command or category…" value={commandQuery} onChange={(event) => setCommandQuery(event.target.value)} />{commandQuery && <button aria-label="Clear command search" onClick={() => setCommandQuery('')}><X size={13} /></button>}</label><label><span className="sr-only">Filter command catalog by platform</span><select className="input" aria-label="Filter command catalog by platform" value={commandPlatform} onChange={(event) => setCommandPlatform(event.target.value as PlatformId | 'all')}><option value="all">All platforms</option>{platformOptions.map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label><span className="toolbar-count">{visibleCommands.length} of {commands.length} commands</span></div>{visibleCommands.length ? <div className="command-grid">{visibleCommands.map((command) => <label key={command.id} className={`command-option${selectedCommands.includes(command.id) ? ' is-selected' : ''}`}><input type="checkbox" aria-label={`Select ${command.command}; catalog supports ${command.supportedPlatforms.length} of 8 platforms`} checked={selectedCommands.includes(command.id)} onChange={() => toggleCommand(command.id)} /><span><code>{command.command}</code><small>{command.category} · catalog on {command.supportedPlatforms.length}/8 platforms</small></span><CheckCircle2 size={16} /></label>)}</div> : <EmptyState title="No catalog commands match" body="Change the text or platform filter. Existing selections and execution order are preserved." action={<button className="btn btn-secondary" onClick={() => { setCommandQuery(''); setCommandPlatform('all'); }}>Clear command filters</button>} />}</section><aside className="sticky-summary"><span className="eyebrow">Execution order</span>{selected.length === 0 ? <p className="muted">Choose at least one command.</p> : <ol className="ordered-commands">{selected.map((command, index) => <li key={command.id}><span>{index + 1}</span><div className="ordered-command-copy"><code>{command.command}</code><small className={compatibilityText(command).startsWith('Catalog not') ? 'tone-warning' : ''}>{compatibilityText(command)}</small></div><button aria-label={`Move ${command.command} up`} disabled={index === 0} onClick={() => move(index, -1)}><ArrowUp size={12} /></button><button aria-label={`Move ${command.command} down`} disabled={index === selected.length - 1} onClick={() => move(index, 1)}><ArrowDown size={12} /></button></li>)}</ol>}<dl className="summary-list"><div><dt>Catalog commands</dt><dd>{commands.length}</dd></div><div><dt>Selected</dt><dd>{selected.length}</dd></div><div><dt>Potential tasks</dt><dd>{(targetEstimate * selected.length).toLocaleString()}</dd></div></dl><p className="tiny-note">Compatibility text reports catalog advertisement only. Per-device unsupported outcomes remain explicit; the console does not estimate parser success.</p><button className="btn btn-primary btn-block" disabled={selected.length === 0} onClick={() => setStep(3)}>Continue to execution <ArrowRight size={14} /></button></aside></div>}

    {step === 3 && <div className="split-layout"><section className="panel execution-panel"><div className="panel-heading"><div><h2>Execution mode</h2><small>The result records its backend and whether evidence is synthetic.</small></div></div><div className="mode-grid"><button className={`mode-card${mode === 'real' ? ' is-selected' : ''}`} disabled={realModeUnavailable} title={statusResource.data?.mode === 'demo' ? 'Synthetic demo mode never contacts real devices' : !statusResource.data ? 'Real mode stays disabled until API mode is verified' : undefined} onClick={() => setMode('real')}><span className="radio-dot" /><Network size={20} /><strong>Real network{realModeUnavailable ? ' · unavailable' : ''}</strong><small>{statusResource.data?.mode === 'demo' ? 'Synthetic demo mode cannot open device sessions.' : 'Use the configured Nornir executor and an environment-backed credential reference.'}</small></button><button className={`mode-card${mode === 'emulated' ? ' is-selected' : ''}`} onClick={() => setMode('emulated')}><span className="radio-dot" /><Cpu size={20} /><strong>Emulated</strong><small>Use CliSynth with the active OutputFSM definitions.</small></button><button className="mode-card" disabled title="Hybrid execution is not implemented in this release"><span className="radio-dot" /><Command size={20} /><strong>Hybrid · unavailable</strong><small>Planned; this release does not silently fall back between evidence sources.</small></button></div></section><aside className="sticky-summary"><span className="eyebrow">Selected mode</span><strong className="summary-title">{mode}</strong><p>{mode === 'real' ? 'The API rejects this request unless a real executor and credential reference are configured.' : 'No real device sessions will be opened.'}</p><button className="btn btn-primary btn-block" onClick={() => setStep(4)}>Continue to review <ArrowRight size={14} /></button></aside></div>}

    {step === 4 && <div className="split-layout review-layout"><Blueprint className="review-impact"><div className="panel-heading"><div><h2>Resolved impact</h2><small>Values below come from the selected API snapshot and selector preview.</small></div></div><div className="impact-grid"><div><strong>{targetEstimate.toLocaleString()}</strong><span>target devices</span></div><div><strong>{selected.length}</strong><span>ordered commands</span></div><div><strong>{(targetEstimate * selected.length).toLocaleString()}</strong><span>target-command tasks</span></div></div><dl className="review-details"><div><dt>Mode</dt><dd>{mode}</dd></div><div><dt>Snapshot</dt><dd><code>{snapshotId}</code></dd></div><div><dt>Snapshot revision</dt><dd><code>{preview?.inventoryRevision ?? snapshot?.revision ?? 'not resolved'}</code></dd></div><div><dt>Selector</dt><dd><code>{summarizeCondition(selector)}</code></dd></div><div><dt>Commands</dt><dd>{selected.map((command) => command.command).join(' · ')}</dd></div></dl>{mode === 'real' && <div className="warning-callout"><AlertTriangle size={15} /><span>Real mode contacts devices. The backend and executor independently enforce configuration and command admission.</span></div>}</Blueprint><aside className="sticky-summary approval-card"><span className="eyebrow">Submission confirmation</span><h2>Queue this run</h2><p>Queued is not success. Follow persisted task outcomes and terminal state in Runs &amp; History.</p><label className="approval-check"><input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} /><span>I reviewed the resolved target count, mode, and ordered commands.</span></label><label className="field"><span>Run name</span><input className="input" value={name} onChange={(event) => setName(event.target.value)} /></label>{submitError && <div className="error-callout">{submitError.message}</div>}<button className="btn btn-primary btn-block" disabled={!confirmed || !name.trim() || submitting || targetEstimate === 0} onClick={submit}>{submitting ? 'Submitting…' : 'Queue run'}</button><button className="btn btn-ghost btn-block" onClick={() => setStep(3)}><ArrowLeft size={14} />Back to execution</button></aside></div>}
  </div>;
}
