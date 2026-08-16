import { ArrowRight, Command, RefreshCw, TestTubeDiagonal } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { EmptyState, ErrorState, LoadingState } from '../components/StatePanel';
import { Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

const number = new Intl.NumberFormat('en-US');

export function Dashboard() {
  const navigate = useNavigate();
  const summary = useResource(() => api.getDashboard());
  const runs = useResource(() => api.getRuns());
  if (summary.loading || runs.loading) return <div className="page"><LoadingState label="Loading the operational picture…" /></div>;
  if (summary.error) return <div className="page"><ErrorState error={summary.error} onRetry={summary.reload} /></div>;
  if (runs.error) return <div className="page"><ErrorState error={runs.error} onRetry={runs.reload} /></div>;
  const data = summary.data!;
  const activeRuns = runs.data!.filter((run) => run.state === 'running' || run.state === 'queued');
  const failedRuns = runs.data!.filter((run) => run.state === 'failed').slice(0, 5);
  const syntheticDashboard = runs.data!.length > 0 && runs.data!.every((run) => run.synthetic);
  return <div className="page dashboard-page">
    <div className="page-heading">
      <div><h1>Overview</h1><p>{syntheticDashboard ? 'Generated sample metrics from the typed demo adapter; not production telemetry.' : 'API-reported execution, validation, and inventory state.'}</p></div>
      <div className="page-actions"><button className="btn btn-primary" onClick={() => navigate('/commands')}><Command size={14} />Run commands</button><button className="btn btn-secondary" onClick={() => navigate('/validations')}><TestTubeDiagonal size={14} />Run validations</button><button className="btn btn-secondary" onClick={() => navigate('/settings')}><RefreshCw size={14} />Inventory sources</button></div>
    </div>

    {syntheticDashboard && <Blueprint className="repo-banner"><div><strong>Synthetic demo dashboard</strong><code>Counts, run history, outcome trends, and inventory shown below are generated examples.</code></div></Blueprint>}

    <div className="metric-grid">
      <Blueprint className="metric-card"><span>Active runs</span><strong>{data.activeRuns}</strong><small>queued, running, or cancelling</small></Blueprint>
      <Blueprint className="metric-card"><span>Remaining tasks</span><strong>{number.format(data.queuedTasks)}</strong><small>calculated from persisted run progress</small></Blueprint>
      <Blueprint className="metric-card"><span>Validation failures · 24h</span><strong>{number.format(data.validationFailures)}</strong><small>reported failed validation tasks</small></Blueprint>
      <Blueprint className="metric-card"><span>Inventory freshness</span><strong>{data.inventoryAgeHours}h</strong><small>{number.format(data.inventoryDevices)} devices in current inventory</small></Blueprint>
    </div>

    <div className="dashboard-grid">
      <div className="dashboard-main">
        <section className="panel">
          <div className="panel-heading"><h2>Active runs</h2><button className="btn btn-ghost" onClick={() => navigate('/runs')}>Run history <ArrowRight size={13} /></button></div>
          <div className="table-wrap"><table className="table interactive-table"><thead><tr><th>Run</th><th>Mode</th><th>Targets</th><th>Progress</th><th>State</th></tr></thead><tbody>
            {activeRuns.map((run) => <tr key={run.id} onClick={() => navigate(`/runs/${run.id}`)} tabIndex={0} onKeyDown={(event) => { if (event.key === 'Enter') navigate(`/runs/${run.id}`); }}>
              <td><strong className="link-tone">{run.name}</strong><small className="cell-meta mono">{run.id} · {run.commands.length} commands · {run.actor}</small></td>
              <td>{run.mode}</td><td className="numeric">{number.format(run.targets)}</td>
              <td><div className="progress"><span style={{ width: `${run.tasks ? run.completed / run.tasks * 100 : 0}%` }} /></div><small className="cell-meta">{number.format(run.completed)} / {number.format(run.tasks)} tasks</small></td>
              <td><Status tone={run.state} pulse={run.state === 'running'} /></td>
            </tr>)}
          </tbody></table></div>
        </section>

        <section className="panel chart-panel">
          <div className="panel-heading"><div><h2>Validation outcomes · last 14 days</h2><small>Evaluated tasks only; missing evidence remains Unknown.</small></div><div className="chart-legend"><span className="tone-pass">Pass</span><span className="tone-fail">Fail</span><span className="tone-error">Error</span><span className="tone-unknown">Unknown</span></div></div>
          {data.dailyOutcomes.length ? <div className="outcome-chart" role="img" aria-label="Stacked validation outcome chart for the last fourteen days">{data.dailyOutcomes.map((day) => <div className="outcome-day" key={day.date} title={`${day.date}: ${day.pass}% pass`}><span className="bar bar--unknown" style={{ height: `${day.unknown}%` }} /><span className="bar bar--error" style={{ height: `${day.error}%` }} /><span className="bar bar--fail" style={{ height: `${day.fail}%` }} /><span className="bar bar--pass" style={{ height: `${day.pass}%` }} /><small>{day.date.split(' ').at(-1)}</small></div>)}</div> : <EmptyState title="No 14-day validation series yet" body="Outcome history appears after validation runs complete." />}
        </section>

        <section className="panel capacity-panel"><div className="panel-heading"><h2>Execution capacity</h2><span>Live worker-cell telemetry is not exposed by this API release</span></div><EmptyState title="Capacity telemetry unavailable" body="Run progress above is authoritative. Per-cell sessions, throttling, and budgets will appear only after the scheduler metrics contract is implemented." /></section>
      </div>

      <aside className="attention-panel panel"><div className="panel-heading"><h2>Failed runs</h2><span>{failedRuns.length}</span></div>{failedRuns.length ? failedRuns.map((run) => <button key={run.id} onClick={() => navigate(`/runs/${run.id}`)}><Status tone="failed" /><span><strong>{run.name}</strong><small>{run.fail} failed tasks · {run.id}</small></span></button>) : <EmptyState title="No failed runs in loaded history" body="This view does not infer incidents from missing telemetry." />}</aside>
    </div>
  </div>;
}
