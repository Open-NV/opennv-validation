import { CheckSquare2, Command, Download, Filter, Search, SlidersHorizontal, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { Device, PlatformId } from '../api/types';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { ConditionBuilder } from '../components/ConditionBuilder';
import { defaultSelector } from '../components/conditionModel';
import { EmptyState, ErrorState, LoadingState } from '../components/StatePanel';
import { PlatformBadge, Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

export function Inventory() {
  const navigate = useNavigate();
  const resource = useResource(() => api.getDevices());
  const summaryResource = useResource(() => api.getDashboard());
  const snapshotsResource = useResource(() => api.getInventorySnapshots());
  const [query, setQuery] = useState('');
  const [platform, setPlatform] = useState<PlatformId | 'all'>('all');
  const [role, setRole] = useState('all');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [drawer, setDrawer] = useState<Device | null>(null);
  const [advanced, setAdvanced] = useState(false);
  const [selector, setSelector] = useState(defaultSelector);

  const devices = useMemo(() => resource.data ?? [], [resource.data]);
  const roles = useMemo(() => [...new Set(devices.map((device) => device.role))], [devices]);
  const filtered = useMemo(() => devices.filter((device) => {
    const needle = query.toLowerCase();
    return (platform === 'all' || device.platform === platform) && (role === 'all' || device.role === role) &&
      (!needle || [device.name, device.managementIp, device.site, device.version].some((value) => value.toLowerCase().includes(needle)));
  }), [devices, platform, role, query]);
  const toggle = (id: string) => setSelected((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const selectPage = () => setSelected((current) => current.size === filtered.length ? new Set() : new Set(filtered.map((device) => device.id)));
  const openCommandRunner = (fallback?: Device) => {
    const selectedNames = devices.filter((device) => selected.has(device.id)).map((device) => device.name);
    const targetDeviceNames = selectedNames.length ? selectedNames : fallback ? [fallback.name] : [];
    navigate('/commands', { state: targetDeviceNames.length ? { targetDeviceNames } : undefined });
  };

  if (resource.loading || summaryResource.loading || snapshotsResource.loading) return <div className="page"><LoadingState label="Resolving inventory snapshot…" /></div>;
  const loadError = resource.error ?? summaryResource.error ?? snapshotsResource.error;
  if (loadError) return <div className="page"><ErrorState error={loadError} onRetry={() => { resource.reload(); summaryResource.reload(); snapshotsResource.reload(); }} /></div>;
  const snapshot = snapshotsResource.data?.[0];
  const missingImageCount = devices.filter((device) => !device.image).length;
  const exportDevices = () => { const blob = new Blob([JSON.stringify(devices, null, 2)], { type: 'application/json' }); const href = URL.createObjectURL(blob); const anchor = document.createElement('a'); anchor.href = href; anchor.download = 'opennv-loaded-devices.json'; anchor.click(); URL.revokeObjectURL(href); };
  return <div className="page inventory-page">
    <div className="page-heading"><div><h1>Devices</h1><p>Devices returned by the API, with the current immutable snapshot identified separately.</p></div><div className="page-actions"><button className="btn btn-secondary" onClick={exportDevices}><Download size={14} />Export loaded rows</button><button className="btn btn-primary" onClick={() => openCommandRunner()}><Command size={14} />{selected.size ? `Run commands for ${selected.size} selected` : 'Open Command Runner'}</button></div></div>
    <Blueprint className="inventory-summary"><div><span>Latest snapshot</span><code>{snapshot?.id ?? 'not available'}</code></div><div><span>Snapshot label</span><Status tone={snapshot ? 'healthy' : 'error'}>{snapshot?.quality ?? 'unavailable'}</Status></div><div><span>Current inventory</span><strong>{summaryResource.data!.inventoryDevices.toLocaleString()}</strong></div><div><span>Loaded rows</span><strong>{devices.length}</strong></div><div><span>Rows missing image</span><strong className={missingImageCount ? 'tone-warning' : 'tone-pass'}>{missingImageCount}</strong></div></Blueprint>
    <div className="toolbar">
      <label className="search-field"><Search size={14} /><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Filter name, IP, site, version…" aria-label="Filter devices" />{query && <button onClick={() => setQuery('')} aria-label="Clear search"><X size={13} /></button>}</label>
      <label><span className="sr-only">Platform</span><select className="input" value={platform} onChange={(event) => setPlatform(event.target.value as PlatformId | 'all')}><option value="all">All platforms</option>{[...new Map(devices.map((device) => [device.platform, device.platformLabel])).entries()].map(([id, label]) => <option value={id} key={id}>{label}</option>)}</select></label>
      <label><span className="sr-only">Role</span><select className="input" value={role} onChange={(event) => setRole(event.target.value)}><option value="all">All roles</option>{roles.map((value) => <option key={value}>{value}</option>)}</select></label>
      <button className={`btn btn-secondary${advanced ? ' is-active' : ''}`} onClick={() => setAdvanced((open) => !open)}><SlidersHorizontal size={14} />Advanced logic</button>
      <span className="toolbar-count">{filtered.length} of {devices.length} sample devices</span>
    </div>
    {advanced && <Blueprint className="advanced-filter"><div className="panel-heading"><div><h2>Advanced selector builder</h2><small>Use this expression in Command Runner for an authoritative server-side preview. The loaded table is filtered only by the controls above.</small></div><button className="btn btn-secondary" onClick={() => setAdvanced(false)}>Close builder</button></div><ConditionBuilder value={selector} onChange={setSelector} /></Blueprint>}
    {filtered.length === 0 ? <EmptyState title="No devices match" body="Broaden the filters or clear the query to restore the inventory sample." action={<button className="btn btn-secondary" onClick={() => { setQuery(''); setPlatform('all'); setRole('all'); }}><Filter size={14} />Clear filters</button>} /> : <section className="panel table-panel"><div className="table-wrap"><table className="table interactive-table inventory-table"><thead><tr><th><button className="checkbox-button" onClick={selectPage} aria-label="Select displayed devices" aria-pressed={selected.size === filtered.length}><CheckSquare2 size={14} /></button></th><th>Device</th><th>Mgmt IP</th><th>Platform</th><th>Role</th><th>Site</th><th>Version</th><th>Record completeness</th></tr></thead><tbody>
      {filtered.map((device) => <tr key={device.id} onClick={() => setDrawer(device)}><td onClick={(event) => event.stopPropagation()}><input type="checkbox" aria-label={`Select ${device.name}`} checked={selected.has(device.id)} onChange={() => toggle(device.id)} /></td><td><strong className="link-tone">{device.name}</strong><small className="cell-meta">{device.status}</small></td><td className="mono">{device.managementIp}</td><td><PlatformBadge>{device.platformLabel}</PlatformBadge></td><td>{device.role}</td><td>{device.site}</td><td className="mono">{device.version}</td><td><Status tone={device.image ? 'healthy' : 'warning'}>{device.image ? 'image reported' : 'image missing'}</Status></td></tr>)}
    </tbody></table></div></section>}
    {drawer && <><button className="drawer-scrim" aria-label="Close device details" onClick={() => setDrawer(null)} /><aside className="drawer" aria-label={`${drawer.name} details`}><div className="drawer__head"><div><h2>{drawer.name}</h2><code>{drawer.id}</code></div><button className="btn btn-icon" onClick={() => setDrawer(null)} aria-label="Close device details"><X size={16} /></button></div><div className="drawer__body">
      <div className="device-hero"><PlatformBadge>{drawer.platformLabel}</PlatformBadge><Status tone={drawer.image ? 'healthy' : 'warning'}>{drawer.image ? 'image reported' : 'image missing'}</Status></div>
      <dl className="detail-list"><div><dt>Management IP</dt><dd className="mono">{drawer.managementIp}</dd></div><div><dt>Version</dt><dd className="mono">{drawer.version}</dd></div><div><dt>Software image</dt><dd className="mono">{drawer.image ?? <span className="tone-warning">missing</span>}</dd></div><div><dt>Role / site</dt><dd>{drawer.role} · {drawer.site}</dd></div><div><dt>Region</dt><dd>{drawer.region}</dd></div><div><dt>Tags</dt><dd>{drawer.tags.join(', ')}</dd></div></dl>
      <section className="evidence-note"><h3>Inventory record</h3><p>These fields came from the loaded API inventory. Execution backend and parser support are resolved only when a run is admitted.</p></section>
    </div><div className="drawer__actions"><button className="btn btn-secondary" onClick={() => toggle(drawer.id)}>{selected.has(drawer.id) ? 'Remove from selection' : 'Add to selection'}</button><button className="btn btn-primary" onClick={() => openCommandRunner(drawer)}><Command size={14} />{selected.size ? `Run commands for ${selected.size} selected` : 'Run commands for this device'}</button></div></aside></>}
  </div>;
}
