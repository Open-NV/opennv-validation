import { ArrowLeft, FileCheck2, Filter, Play, Search, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { ConditionGroup, Run, RunMode, ValidationSuite } from '../api/types';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { ConditionBuilder } from '../components/ConditionBuilder';
import { defaultSelector } from '../components/conditionModel';
import { Modal } from '../components/Modal';
import { EmptyState, ErrorState, LoadingState } from '../components/StatePanel';
import { PlatformBadge, Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

type SuiteTab = 'overview' | 'checks';

export function Validations() {
  const navigate = useNavigate();
  const resource = useResource(() => api.getSuites());
  const runsResource = useResource(() => api.getRuns());
  const statusResource = useResource(() => api.status());
  const [query, setQuery] = useState('');
  const [trust, setTrust] = useState('all');
  const [selected, setSelected] = useState<ValidationSuite | null>(null);
  const [tab, setTab] = useState<SuiteTab>('overview');
  const [runSuite, setRunSuite] = useState<ValidationSuite | null>(null);
  const [mode, setMode] = useState<RunMode>('emulated');
  const [selector, setSelector] = useState(defaultSelector);
  const [baselineRun, setBaselineRun] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<Error | null>(null);
  const suites = useMemo(() => resource.data ?? [], [resource.data]);
  const completedBaselines = useMemo(() => (runsResource.data ?? []).filter((run) => run.state === 'completed'), [runsResource.data]);
  const filtered = useMemo(() => suites.filter((suite) => (trust === 'all' || suite.trust === trust) && (!query || `${suite.name} ${suite.description} ${suite.owner}`.toLowerCase().includes(query.toLowerCase()))), [query, suites, trust]);
  const openSuite = (suite: ValidationSuite) => { setSelected(suite); setTab('overview'); };
  const submitRun = async () => {
    if (!runSuite) return;
    setSubmitting(true); setSubmitError(null);
    try {
      const snapshots = await api.getInventorySnapshots();
      if (!snapshots.length) throw new Error('No immutable inventory snapshot is available.');
      const suiteSelector: ConditionGroup = { id: 'suite-overlay', kind: 'group', combinator: 'and', children: [selector, { id: 'suite-platforms', kind: 'rule', field: 'platform', operator: 'is one of', value: runSuite.platforms.join(',') }] };
      const preview = await api.previewTargets(suiteSelector, snapshots[0].id);
      if (!preview.total) throw new Error('The selector and suite platform applicability match no devices.');
      const run = await api.createRun({ name: `${runSuite.name} — manual run`, mode, selector, targetEstimate: preview.total, commands: [], suite: runSuite.name, baselineRun: baselineRun || undefined, inventorySnapshot: snapshots[0].id });
      navigate(`/runs/${run.id}`);
    } catch (reason) {
      setSubmitError(reason instanceof Error ? reason : new Error(String(reason)));
      setSubmitting(false);
    }
  };
  if (resource.loading || runsResource.loading) return <div className="page"><LoadingState label="Loading validation definitions…" /></div>;
  const resourceError = resource.error ?? runsResource.error;
  if (resourceError) return <div className="page"><ErrorState error={resourceError} onRetry={() => { resource.reload(); runsResource.reload(); }} /></div>;
  const demoMode = statusResource.data?.mode === 'demo';
  const realModeUnavailable = !statusResource.data || demoMode;

  if (selected) {
    const checks = selected.checkDefinitions ?? [];
    return <div className="page suite-detail"><button className="back-link" onClick={() => setSelected(null)}><ArrowLeft size={14} />Validation catalog</button><div className="page-heading"><div><div className="heading-line"><h1>{selected.name}</h1><Status tone={selected.trust}>{selected.trust}</Status><span className="tag tag-neutral">{selected.revision}</span></div><p>{selected.description}</p><code className="revision-line">Loaded from the active validation catalog · {selected.checks} checks</code></div><div className="page-actions"><button className="btn btn-primary" onClick={() => { setSubmitError(null); setRunSuite(selected); }}><Play size={14} />Run suite</button></div></div><div className="tabs" role="tablist" aria-label="Suite details">{([['overview', 'Overview'], ['checks', `Checks (${selected.checks})`]] as Array<[SuiteTab, string]>).map(([id, label]) => <button role="tab" aria-selected={tab === id} className={tab === id ? 'is-active' : ''} key={id} onClick={() => setTab(id)}>{label}</button>)}</div>{tab === 'overview' && <div className="detail-grid"><div className="stack"><Blueprint className="suite-applicability"><h2>Server-enforced applicability</h2><code>platform IN ({selected.platforms.join(', ')})<br />AND the run selector</code><small>The backend intersects both expressions against the pinned inventory snapshot. The admitted run records the resolved target count.</small></Blueprint><section className="panel"><div className="panel-heading"><h2>Platforms</h2><span>{selected.checks} loaded checks</span></div><div className="badge-cloud">{selected.platforms.map((platform) => <PlatformBadge key={platform}>{platform}</PlatformBadge>)}</div></section></div><aside className="stack"><section className="panel"><h2>Outcome semantics</h2><div className="semantic-grid"><div><Status tone="pass" /><p>Assertion evaluated true with available evidence.</p></div><div><Status tone="fail" /><p>Assertion evaluated false.</p></div><div><Status tone="error" /><p>Collection or processing failed.</p></div><div><Status tone="unknown" /><p>Evidence was absent or indeterminate.</p></div></div></section><Blueprint className="provenance-card"><h2>Catalog metadata</h2><dl className="detail-list"><div><dt>Version</dt><dd className="mono">{selected.revision}</dd></div><div><dt>Definitions</dt><dd>{selected.checks}</dd></div><div><dt>Unique commands</dt><dd>{selected.commands}</dd></div><div><dt>Owner</dt><dd>{selected.owner}</dd></div></dl><p className="tiny-note">Commit signatures and review provenance are not reported by the current API and are intentionally not inferred here.</p></Blueprint></aside></div>}{tab === 'checks' && <section className="panel table-panel">{checks.length ? <div className="table-wrap"><table className="table checks-table"><thead><tr><th>#</th><th>Check</th><th>Evidence command</th><th>Severity</th></tr></thead><tbody>{checks.map((check, index) => <tr key={check.id}><td className="mono">{String(index + 1).padStart(2, '0')}</td><td><strong>{check.name}</strong><small className="cell-meta mono">{check.id}</small></td><td className="mono">{check.command}</td><td><Status tone={check.severity === 'critical' ? 'fail' : check.severity === 'warning' ? 'warning' : 'info'}>{check.severity ?? 'not specified'}</Status></td></tr>)}</tbody></table></div> : <EmptyState title="Check details unavailable" body="The API reported the suite count but did not return individual definitions." />}</section>}{runSuite && <RunSuiteDialog suite={runSuite} mode={mode} setMode={setMode} selector={selector} setSelector={setSelector} baselineRun={baselineRun} setBaselineRun={setBaselineRun} baselines={completedBaselines} submitting={submitting} error={submitError} realModeUnavailable={realModeUnavailable} onClose={() => setRunSuite(null)} onSubmit={submitRun} />}</div>;
  }

  return <div className="page validations-page"><div className="page-heading"><div><h1>Validation Catalog</h1><p>Definitions loaded and validated by the active OpenNV API.</p></div><div className="page-actions"><button className="btn btn-secondary" disabled title="Use Repositories to configure catalog sources">Import via Repositories</button><button className="btn btn-primary" disabled title="Authoring UI is not implemented in this release"><FileCheck2 size={14} />Create suite</button></div></div><Blueprint className="repo-banner"><FileCheck2 size={16} /><div><strong>Active validation catalog</strong><code>API-loaded definitions</code></div><Status tone="healthy">Loaded</Status><span>{suites.reduce((sum, suite) => sum + suite.checks, 0)} checks</span></Blueprint><div className="toolbar"><label className="search-field"><Search size={14} /><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search suites and platforms…" aria-label="Search validation catalog" />{query && <button onClick={() => setQuery('')} aria-label="Clear search"><X size={13} /></button>}</label><label><span className="sr-only">Trust state</span><select className="input" value={trust} onChange={(event) => setTrust(event.target.value)}><option value="all">All load states</option><option value="verified">Validated</option><option value="warning">Warning</option><option value="draft">Draft</option></select></label><span className="toolbar-count">{filtered.length} suites · {filtered.reduce((sum, suite) => sum + suite.checks, 0)} checks</span></div>{filtered.length === 0 ? <EmptyState title="No suites match" body="Try another search or load-state filter." action={<button className="btn btn-secondary" onClick={() => { setQuery(''); setTrust('all'); }}><Filter size={14} />Clear filters</button>} /> : <section className="panel table-panel"><div className="table-wrap"><table className="table interactive-table suite-table"><thead><tr><th>Suite</th><th>Platforms</th><th>Checks</th><th>Commands</th><th>Version</th><th /></tr></thead><tbody>{filtered.map((suite) => <tr key={suite.id} onClick={() => openSuite(suite)}><td><strong className="link-tone">{suite.name}</strong><small className="cell-meta">{suite.description}</small></td><td><div className="platform-stack">{suite.platforms.slice(0, 3).map((item) => <PlatformBadge key={item}>{item}</PlatformBadge>)}{suite.platforms.length > 3 && <small>+{suite.platforms.length - 3}</small>}</div></td><td className="numeric">{suite.checks}</td><td className="numeric">{suite.commands}</td><td><code>{suite.revision}</code></td><td><button className="btn btn-secondary" onClick={(event) => { event.stopPropagation(); setSubmitError(null); setRunSuite(suite); }}><Play size={13} />Run</button></td></tr>)}</tbody></table></div></section>}{runSuite && <RunSuiteDialog suite={runSuite} mode={mode} setMode={setMode} selector={selector} setSelector={setSelector} baselineRun={baselineRun} setBaselineRun={setBaselineRun} baselines={completedBaselines} submitting={submitting} error={submitError} realModeUnavailable={realModeUnavailable} onClose={() => setRunSuite(null)} onSubmit={submitRun} />}</div>;
}

function RunSuiteDialog({ suite, mode, setMode, selector, setSelector, baselineRun, setBaselineRun, baselines, submitting, error, realModeUnavailable, onClose, onSubmit }: { suite: ValidationSuite; mode: RunMode; setMode: (mode: RunMode) => void; selector: typeof defaultSelector; setSelector: (selector: typeof defaultSelector) => void; baselineRun: string; setBaselineRun: (id: string) => void; baselines: Run[]; submitting: boolean; error: Error | null; realModeUnavailable: boolean; onClose: () => void; onSubmit: () => void }) {
  return <Modal title={`Run ${suite.name}`} onClose={onClose} wide actions={<><button className="btn btn-secondary" onClick={onClose}>Cancel</button><button className="btn btn-primary" onClick={onSubmit} disabled={submitting}><Play size={14} />{submitting ? 'Resolving and submitting…' : 'Resolve and queue'}</button></>}><div className="run-suite-form"><div className="field"><span>Execution mode</span><div className="seg"><button className={`seg-opt${mode === 'real' ? ' is-active' : ''}`} disabled={realModeUnavailable} title={realModeUnavailable ? 'Real mode stays disabled until a live API mode is verified' : undefined} onClick={() => setMode('real')}>real{realModeUnavailable ? ' · unavailable' : ''}</button><button className={`seg-opt${mode === 'emulated' ? ' is-active' : ''}`} onClick={() => setMode('emulated')}>emulated</button><button className="seg-opt" disabled title="Hybrid mode is not implemented">hybrid · unavailable</button></div></div><label className="field"><span>Before-run evidence (optional)</span><select className="input" value={baselineRun} onChange={(event) => setBaselineRun(event.target.value)}><option value="">No baseline — baseline-dependent checks return unknown</option>{baselines.map((run) => <option key={run.id} value={run.id}>{run.name} · {run.id}</option>)}</select><small>Choose a completed command or validation run. Matching device-and-command parsed evidence is attached immutably to this run.</small></label><div><h3>Applicability overlay</h3><p className="muted">The server combines this selector with platform IN ({suite.platforms.join(', ')}) using AND.</p><ConditionBuilder value={selector} onChange={setSelector} /></div>{error && <div className="error-callout">{error.message}</div>}</div></Modal>;
}
