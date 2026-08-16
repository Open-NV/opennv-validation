import { ArrowLeft, Ban, ChevronRight, Download, Search, X } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import type { EventRecord, Outcome, ResultPage, Run, TaskResult } from '../api/types';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { Modal } from '../components/Modal';
import { EmptyState, ErrorState, LoadingState } from '../components/StatePanel';
import { PlatformBadge, Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

const number = new Intl.NumberFormat('en-US');

export function Runs() {
  const { runId } = useParams();
  return runId ? <RunDetail runId={runId} /> : <RunHistory />;
}

function RunHistory() {
  const navigate = useNavigate();
  const resource = useResource(() => api.getRuns());
  const [query, setQuery] = useState('');
  const [state, setState] = useState('all');
  const [type, setType] = useState('all');
  const runs = useMemo(() => resource.data ?? [], [resource.data]);
  const filtered = useMemo(() => runs.filter((run) => (state === 'all' || run.state === state) && (type === 'all' || run.type === type) && (!query || `${run.name} ${run.id} ${run.suite ?? ''}`.toLowerCase().includes(query.toLowerCase()))), [query, runs, state, type]);
  const terminalTasks = runs.reduce((sum, run) => sum + run.completed, 0);
  const passedTasks = runs.reduce((sum, run) => sum + run.pass, 0);
  const passRate = terminalTasks ? `${(100 * passedTasks / terminalTasks).toFixed(1)}%` : '—';
  const syntheticHistory = runs.length > 0 && runs.every((run) => run.synthetic);
  if (resource.loading) return <div className="page"><LoadingState label="Loading persisted run history…" /></div>;
  if (resource.error) return <div className="page"><ErrorState error={resource.error} onRetry={resource.reload} /></div>;
  const exportHistory = () => downloadJson('opennv-run-history.json', runs);
  return <div className="page runs-page"><div className="page-heading"><div><h1>Runs &amp; History</h1><p>{syntheticHistory ? 'Synthetic in-memory demo history; these rows are not persisted operational records.' : 'Search command and validation executions returned by the API.'}</p></div><div className="page-actions"><button className="btn btn-secondary" onClick={exportHistory}><Download size={14} />Export loaded history</button></div></div>{syntheticHistory && <Blueprint className="repo-banner"><div><strong>Synthetic demo evidence</strong><code>All run rows, counts, outcomes, and identities on this screen are generated examples.</code></div></Blueprint>}<div className="metric-grid metric-grid--compact"><Blueprint className="metric-card"><span>Running</span><strong>{runs.filter((run) => run.state === 'running').length}</strong><small>{syntheticHistory ? 'synthetic sample' : 'reported by the API'}</small></Blueprint><Blueprint className="metric-card"><span>Completed</span><strong>{runs.filter((run) => run.state === 'completed').length}</strong><small>in the loaded history</small></Blueprint><Blueprint className="metric-card"><span>Observed pass rate</span><strong>{passRate}</strong><small>across reported terminal tasks</small></Blueprint><Blueprint className="metric-card"><span>History rows</span><strong>{runs.length}</strong><small>current API result set</small></Blueprint></div><div className="toolbar"><label className="search-field"><Search size={14} /><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search run name or ID…" aria-label="Search runs" />{query && <button onClick={() => setQuery('')} aria-label="Clear search"><X size={13} /></button>}</label><label><span className="sr-only">Run state</span><select className="input" value={state} onChange={(event) => setState(event.target.value)}><option value="all">All states</option><option value="running">Running</option><option value="queued">Queued</option><option value="completed">Completed</option><option value="failed">Failed</option><option value="cancelled">Cancelled</option></select></label><label><span className="sr-only">Run type</span><select className="input" value={type} onChange={(event) => setType(event.target.value)}><option value="all">All run types</option><option value="command">Commands</option><option value="validation">Validations</option></select></label><span className="toolbar-count">{filtered.length} runs</span></div>{filtered.length === 0 ? <EmptyState title="No runs match" body="Change the filters or create a command or validation run." /> : <section className="panel table-panel"><div className="table-wrap"><table className="table interactive-table runs-table"><thead><tr><th>Run</th><th>Type / mode</th><th>Targets</th><th>Progress</th><th>Outcomes</th><th>Started</th><th>State</th><th /></tr></thead><tbody>{filtered.map((run) => <tr key={run.id} onClick={() => navigate(`/runs/${run.id}`)}><td><strong className="link-tone">{run.name}</strong><small className="cell-meta mono">{run.id} · {run.inventorySnapshot}</small></td><td><span>{run.type}</span><small className="cell-meta">{run.mode}{run.synthetic ? ' · synthetic' : ''}</small></td><td className="numeric">{number.format(run.targets)}</td><td><div className="progress"><span style={{ width: `${run.tasks ? run.completed / run.tasks * 100 : 0}%` }} /></div><small className="cell-meta">{number.format(run.completed)} / {number.format(run.tasks)}</small></td><td><div className="mini-outcomes"><span className="tone-pass">{number.format(run.pass)} P</span><span className="tone-fail">{number.format(run.fail)} F</span><span className="tone-unknown">{number.format(run.unknown)} U</span></div></td><td>{new Date(run.startedAt).toLocaleDateString()}<small className="cell-meta">{new Date(run.startedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</small></td><td><Status tone={run.state} pulse={run.state === 'running'} /></td><td><ChevronRight size={15} /></td></tr>)}</tbody></table></div></section>}</div>;
}

function RunDetail({ runId }: { runId: string }) {
  const navigate = useNavigate();
  const runResource = useResource(() => api.getRun(runId), [runId]);
  const eventsResource = useResource(() => api.getRunEvents(runId), [runId]);
  const resultsResource = useResource(() => api.getRunResults(runId), [runId]);
  const [cancelOpen, setCancelOpen] = useState(false);
  const [selectedResult, setSelectedResult] = useState<TaskResult | null>(null);
  const [displayRun, setDisplayRun] = useState<Run | null>(null);
  const [resultPage, setResultPage] = useState<ResultPage | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [clock, setClock] = useState(Date.now());
  useEffect(() => { if (runResource.data) setDisplayRun(runResource.data); }, [runResource.data]);
  useEffect(() => { if (resultsResource.data) setResultPage(resultsResource.data); }, [resultsResource.data]);
  useEffect(() => { if (displayRun?.state !== 'running') return; const timer = window.setInterval(() => setClock(Date.now()), 1000); return () => window.clearInterval(timer); }, [displayRun?.state]);
  if (runResource.loading || eventsResource.loading || resultsResource.loading) return <div className="page"><LoadingState label="Loading persisted run evidence…" /></div>;
  const error = runResource.error ?? eventsResource.error ?? resultsResource.error;
  if (error) return <div className="page"><ErrorState error={error} onRetry={() => { runResource.reload(); eventsResource.reload(); resultsResource.reload(); }} /></div>;
  const run = displayRun ?? runResource.data;
  if (!run) return <div className="page"><ErrorState error={new Error('The API returned no run record.')} onRetry={runResource.reload} /></div>;
  const events = Array.isArray(eventsResource.data) ? eventsResource.data : [];
  const rawPage = resultPage ?? resultsResource.data;
  const page: ResultPage = {
    items: Array.isArray(rawPage?.items) ? rawPage.items : [],
    total: Number.isFinite(rawPage?.total) ? Number(rawPage?.total) : 0,
    nextCursor: typeof rawPage?.nextCursor === 'string' && rawPage.nextCursor ? rawPage.nextCursor : null,
  };
  const classified = run.pass + run.fail + run.error + run.unknown + run.unsupported + run.skipped;
  const unclassified = Math.max(run.completed - classified, 0);
  const percent = run.tasks ? Math.round(run.completed / run.tasks * 1000) / 10 : 0;
  const elapsedSeconds = Math.max(0, Math.floor(((run.finishedAt ? new Date(run.finishedAt).getTime() : clock) - new Date(run.startedAt).getTime()) / 1000));
  const elapsedText = `${Math.floor(elapsedSeconds / 60)}m ${String(elapsedSeconds % 60).padStart(2, '0')}s`;
  const cancel = async () => { setDisplayRun(await api.cancelRun(run.id)); setCancelOpen(false); };
  const loadMore = async () => {
    if (!page.nextCursor) return;
    setLoadingMore(true);
    try {
      const next = await api.getRunResults(run.id, page.nextCursor);
      setResultPage({ items: [...page.items, ...(Array.isArray(next.items) ? next.items : [])], total: Number.isFinite(next.total) ? next.total : page.total, nextCursor: next.nextCursor ?? null });
    } finally { setLoadingMore(false); }
  };
  const exportRun = () => downloadJson(`${run.id}-evidence.json`, { run, results: page.items, exportedResults: page.items.length, totalResults: page.total });
  return <div className="page run-detail"><button className="back-link" onClick={() => navigate('/runs')}><ArrowLeft size={14} />Runs &amp; history</button><div className="page-heading"><div><div className="heading-line"><h1>{run.name}</h1><Status tone={run.state} pulse={run.state === 'running'} />{run.synthetic && <Status tone="warning">synthetic demo</Status>}</div><code className="revision-line">{run.id} · {run.mode} · {run.inventorySnapshot} · {run.revision}</code></div><div className="page-actions"><div className="elapsed"><strong>{elapsedText}</strong><small>{run.finishedAt ? `finished ${new Date(run.finishedAt).toLocaleString()}` : run.state}</small></div><button className="btn btn-secondary" onClick={exportRun}><Download size={14} />Export loaded evidence</button>{(run.state === 'running' || run.state === 'queued') && <button className="btn btn-danger" onClick={() => setCancelOpen(true)}><Ban size={14} />Cancel run</button>}</div></div>
    <Blueprint className="progress-panel"><div className="panel-heading"><div><h2>Task progress</h2><small>{number.format(run.completed)} of {number.format(run.tasks)} tasks terminal</small></div><strong>{percent}%</strong></div><div className="progress progress--large"><span className="progress__pass" style={{ width: `${percent}%` }} /></div><div className="progress-legend"><span><i className="tone-pass-bg" />Terminal <b>{number.format(run.completed)}</b></span><span><i className="tone-muted-bg" />Remaining <b>{number.format(Math.max(run.tasks - run.completed, 0))}</b></span></div></Blueprint>
    <div className="outcome-grid">{([['pass', run.pass], ['fail', run.fail], ['error', run.error], ['unknown', run.unknown], ['unsupported', run.unsupported], ['skipped', run.skipped]] as Array<[Outcome, number]>).map(([outcome, count]) => <Blueprint className="outcome-card" key={outcome}><Status tone={outcome} /><strong>{number.format(count)}</strong><small>{run.completed ? (count / run.completed * 100).toFixed(1) : '0.0'}% terminal</small></Blueprint>)}</div>{unclassified > 0 && <div className="warning-callout"><span>{number.format(unclassified)} completed tasks were returned without an outcome-specific count. They are intentionally not inferred as failed, unsupported, or skipped.</span></div>}
    <div className="run-detail-grid"><section className="panel findings-panel"><div className="panel-heading"><div><h2>{run.synthetic ? 'Synthetic task evidence' : 'Persisted task evidence'}</h2><small>{run.synthetic ? `Showing ${number.format(page.items.length)} generated examples from the in-memory demo adapter; nothing on this run is production evidence.` : `Showing ${number.format(page.items.length)} of ${number.format(page.total)} results returned by the API.`}</small></div></div>{page.items.length === 0 ? <EmptyState title="No task evidence yet" body={run.state === 'running' || run.state === 'queued' ? (run.synthetic ? 'The demo adapter has not generated sample results for this run.' : 'Results appear here as shards persist.') : (run.synthetic ? 'This synthetic demo run has no sample task results.' : 'This run has no persisted task results.')} /> : <><div className="table-wrap"><table className="table interactive-table"><thead><tr><th>Device</th><th>Platform</th><th>Check / command</th><th>Outcome</th><th>Backend</th></tr></thead><tbody>{page.items.map((result) => <tr key={result.taskId} onClick={() => setSelectedResult(result)}><td><strong className="link-tone">{result.deviceName}</strong><small className="cell-meta mono">{result.deviceId}</small></td><td><PlatformBadge>{result.platform}</PlatformBadge></td><td>{result.validation?.checkId ?? result.command}<small className="cell-meta">{result.command}</small></td><td><Status tone={resultOutcome(result)} /></td><td><code>{result.backend}</code><small className="cell-meta">{result.synthetic ? 'synthetic demo' : 'real device'}</small></td></tr>)}</tbody></table></div>{page.nextCursor && <button className="btn btn-secondary" disabled={loadingMore} onClick={loadMore}>{loadingMore ? 'Loading…' : 'Load more results'}</button>}</>}</section><section className="panel timeline-panel"><div className="panel-heading"><div><h2>{events.some((event) => event.synthetic) ? 'Synthetic demo timeline' : 'Event timeline'}</h2><small>{events.some((event) => event.synthetic) ? 'Generated in memory; these are not persisted operational events.' : 'Events returned by the API.'}</small></div><Status tone={run.state === 'running' ? 'healthy' : 'info'}>{run.state}</Status></div>{events.length ? events.map((event) => <TimelineEvent key={`${event.at}-${event.kind}`} event={event} />) : <EmptyState title="No events reported" body="The API returned no timeline events for this run." />}</section></div>
    {selectedResult && <EvidenceDrawer result={selectedResult} run={run} onClose={() => setSelectedResult(null)} />}
    {cancelOpen && <Modal title="Cancel this run?" onClose={() => setCancelOpen(false)} actions={<><button className="btn btn-secondary" onClick={() => setCancelOpen(false)}>Keep running</button><button className="btn btn-danger" onClick={cancel}>Request cancellation</button></>}><p>OpenNV will stop admitting queued shards. Results already persisted remain available. The terminal run state is authoritative.</p></Modal>}
  </div>;
}

function resultOutcome(result: TaskResult): Outcome {
  if (result.validation) {
    if (result.validation.state === 'passed') return 'pass';
    if (result.validation.state === 'failed') return 'fail';
    return result.validation.state;
  }
  if (result.state === 'succeeded') return 'pass';
  if (result.state === 'unsupported') return 'unsupported';
  if (result.state === 'cancelled') return 'skipped';
  return 'error';
}

function TimelineEvent({ event }: { event: EventRecord }) {
  return <div className="timeline-row"><code>{new Date(event.at).toLocaleString()}</code><span className={`event-kind event-kind--${event.severity}`}>{event.kind}</span><p>{event.message}</p></div>;
}

function EvidenceDrawer({ result, run, onClose }: { result: TaskResult; run: Run; onClose: () => void }) {
  const [tab, setTab] = useState<'result' | 'raw' | 'lineage'>('result');
  const outcome = resultOutcome(result);
  return <><button className="drawer-scrim" aria-label="Close evidence" onClick={onClose} /><aside className="drawer drawer--wide" aria-label={`${result.deviceName} evidence`}><div className="drawer__head"><div><div className="heading-line"><h2>{result.deviceName}</h2><Status tone={outcome} /></div><code>{result.deviceId} · {result.platform} · {result.command}</code></div><button className="btn btn-icon" onClick={onClose} aria-label="Close evidence"><X size={16} /></button></div><div className="tabs drawer-tabs">{(['result', 'raw', 'lineage'] as const).map((value) => <button key={value} className={tab === value ? 'is-active' : ''} onClick={() => setTab(value)}>{value === 'raw' ? 'Raw CLI' : value[0].toUpperCase() + value.slice(1)}</button>)}</div><div className="drawer__body">{tab === 'result' && <><Blueprint className="assertion-card"><span className="eyebrow">{result.synthetic ? 'Synthetic demo result · not persisted' : 'Persisted result'}</span>{result.validation ? <><dl className="detail-list"><div><dt>Check</dt><dd>{result.validation.checkId}</dd></div><div><dt>Message</dt><dd>{result.validation.message}</dd></div><div><dt>Expected</dt><dd><code>{formatValue(result.validation.expected)}</code></dd></div><div><dt>Actual</dt><dd><code>{formatValue(result.validation.actual)}</code></dd></div></dl><details><summary>Current parsed evidence</summary><pre>{JSON.stringify(result.parsed ?? {}, null, 2)}</pre></details>{result.baseline && <details><summary>Before-run parsed evidence</summary><pre>{JSON.stringify(result.baseline, null, 2)}</pre></details>}</> : <pre>{JSON.stringify(result.parsed ?? {}, null, 2)}</pre>}{result.error && <div className="error-callout"><strong>{result.error.code}</strong>: {result.error.message}</div>}</Blueprint></>}{tab === 'raw' && (result.output ? <pre className="terminal-output">{result.output}</pre> : <EmptyState title={result.synthetic ? 'No synthetic raw output' : 'No raw output persisted'} body={result.error?.message ?? 'This task result did not include raw CLI output.'} />)}{tab === 'lineage' && <ol className="lineage-list">{[`Inventory snapshot · ${run.inventorySnapshot}`, `Inventory revision · ${run.revisionLock.inventory ?? 'not reported'}`, ...(run.baselineRun ? [`Baseline run · ${run.baselineRun}`] : []), `Task · ${result.taskId}`, `Backend · ${result.backend}`, `Evidence source · ${result.synthetic ? 'synthetic demo; not persisted' : 'real device'}`, `Attempt · ${result.attempt}`, `Started · ${new Date(result.startedAt).toISOString()}`, `Finished · ${new Date(result.finishedAt).toISOString()}`].map((item, index) => <li key={item}><span>{index + 1}</span><p>{item}</p></li>)}</ol>}</div></aside></>;
}

function formatValue(value: unknown) { return value === undefined ? 'not reported' : typeof value === 'string' ? value : JSON.stringify(value); }

function downloadJson(name: string, value: unknown) {
  const blob = new Blob([JSON.stringify(value, null, 2)], { type: 'application/json' });
  const href = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = href;
  anchor.download = name;
  anchor.click();
  URL.revokeObjectURL(href);
}
