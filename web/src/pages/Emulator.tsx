import { AlertTriangle, Braces, ChevronRight, Eye, FileCode2, Play, RefreshCw, Search, TerminalSquare, X } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import type { PlatformId } from '../api/types';
import { api } from '../api/client';
import { Blueprint } from '../components/Blueprint';
import { ErrorState, LoadingState } from '../components/StatePanel';
import { PlatformBadge, Status } from '../components/Status';
import { useResource } from '../hooks/useResource';

type EditorTab = 'yaml' | 'processor' | 'template';

const platformOptions: Array<[PlatformId, string]> = [
  ['cisco_ios', 'Cisco IOS'], ['cisco_iosxe', 'Cisco IOS XE'], ['cisco_nxos', 'Cisco NX-OS'],
  ['cisco_iosxr', 'Cisco IOS XR'], ['arista_eos', 'Arista EOS'], ['juniper_junos', 'Juniper Junos'],
  ['f5_tmos', 'F5 BIG-IP TMOS'], ['citrix_adc', 'Citrix ADC / NetScaler'],
];

export function Emulator() {
  const definitionsResource = useResource(() => api.getEmulatorDefinitions());
  const devicesResource = useResource(() => api.getDevices());
  const [definitionId, setDefinitionId] = useState('');
  const [deviceId, setDeviceId] = useState('');
  const [definitionQuery, setDefinitionQuery] = useState('');
  const [definitionPlatform, setDefinitionPlatform] = useState<PlatformId | 'all'>('all');
  const [tab, setTab] = useState<EditorTab>('yaml');
  const [output, setOutput] = useState('');
  const [bindings, setBindings] = useState<Record<string, string>>({});
  const [bytes, setBytes] = useState(0);
  const [renderError, setRenderError] = useState<string | null>(null);
  const [rendering, setRendering] = useState(false);
  const [showWhitespace, setShowWhitespace] = useState(false);
  const definitions = useMemo(() => definitionsResource.data ?? [], [definitionsResource.data]);
  const devices = useMemo(() => devicesResource.data ?? [], [devicesResource.data]);
  const filteredDefinitions = useMemo(() => definitions.filter((item) => {
    const matchesPlatform = definitionPlatform === 'all' || item.platform === definitionPlatform;
    const needle = definitionQuery.trim().toLowerCase();
    return matchesPlatform && (!needle || `${item.command} ${item.id} ${item.platform}`.toLowerCase().includes(needle));
  }), [definitionPlatform, definitionQuery, definitions]);
  const definition = filteredDefinitions.find((item) => item.id === definitionId) ?? filteredDefinitions[0];
  useEffect(() => {
    if (!definition || definition.id === definitionId) return;
    setDefinitionId(definition.id);
    setOutput('');
    setRenderError(null);
  }, [definition, definitionId]);
  const platformDevices = useMemo(() => devices.filter((device) => device.platform === definition?.platform), [definition?.platform, devices]);
  useEffect(() => { if (definition && !platformDevices.some((device) => device.id === deviceId)) setDeviceId(platformDevices[0]?.id ?? ''); }, [definition, deviceId, platformDevices]);
  const draft = definition ? { yaml: definition.yaml, processor: definition.processor, template: definition.template } : null;
  const render = async () => {
    if (!definition || !deviceId) return;
    setRendering(true); setRenderError(null); setOutput('');
    try { const result = await api.renderOutput(definition.id, deviceId); setOutput(result.output); setBytes(result.bytes); setBindings(result.bindings); } catch (reason) { setRenderError(reason instanceof Error ? reason.message : String(reason)); setBindings({}); setBytes(0); } finally { setRendering(false); }
  };
  const rendered = showWhitespace ? output.split('\n').map((line) => `${line.replaceAll(' ', '·')}¬`).join('\n') : output;
  if (definitionsResource.loading || devicesResource.loading) return <div className="page"><LoadingState label="Loading OutputFSM packs…" /></div>;
  if (definitionsResource.error) return <div className="page"><ErrorState error={definitionsResource.error} onRetry={definitionsResource.reload} /></div>;
  return <div className="page emulator-page"><div className="page-heading"><div><h1>OutputFSM Studio</h1><p>Inspect active definitions and render deterministic synthetic CLI from inventory data.</p></div><div className="page-actions"><span className="repo-revision">Active definition · <code>{definition?.revision ?? 'not loaded'}</code></span><button className="btn btn-secondary" disabled title="Definition authoring is Git-based in this release">Save draft · unavailable</button><button className="btn btn-primary" disabled title="Open pull requests in the source repository">Open pull request · unavailable</button></div></div><div className="studio-shell">
    <aside className="pack-browser panel"><div className="pack-browser__head"><strong>Definitions</strong><button className="btn btn-icon" aria-label="Refresh pack" onClick={definitionsResource.reload}><RefreshCw size={14} /></button></div><div className="pack-filters"><label className="search-field compact"><Search size={13} /><input aria-label="Search OutputFSM definitions" placeholder="Search command or definition…" value={definitionQuery} onChange={(event) => setDefinitionQuery(event.target.value)} />{definitionQuery && <button aria-label="Clear definition search" onClick={() => setDefinitionQuery('')}><X size={12} /></button>}</label><label><span className="sr-only">Filter OutputFSM definitions by platform</span><select className="input" aria-label="Filter OutputFSM definitions by platform" value={definitionPlatform} onChange={(event) => setDefinitionPlatform(event.target.value as PlatformId | 'all')}><option value="all">All platforms</option>{platformOptions.map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label></div><div className="pack-tree">{filteredDefinitions.length ? filteredDefinitions.map((item) => <button key={item.id} className={item.id === definition?.id ? 'is-active' : ''} onClick={() => { setDefinitionId(item.id); setOutput(''); setRenderError(null); }}><ChevronRight size={12} /><span><PlatformBadge>{item.platform}</PlatformBadge><code>{item.command}</code></span><Status tone="healthy">loaded</Status></button>) : <div className="pack-empty"><strong>No definitions match</strong><button className="btn btn-secondary" onClick={() => { setDefinitionQuery(''); setDefinitionPlatform('all'); }}>Clear filters</button></div>}</div><div className="pack-stats"><span>{new Set(filteredDefinitions.map((item) => item.platform)).size} visible platforms</span><span>{filteredDefinitions.length} of {definitions.length} definitions</span></div></aside>
    <section className="editor-panel panel"><div className="editor-title"><div><PlatformBadge>{definition?.platform}</PlatformBadge><code>{definition?.command}</code></div><span>{definition?.revision}</span></div><div className="tabs" role="tablist">{([['yaml', 'Definition summary', FileCode2], ['processor', 'Processor summary', Braces], ['template', 'Template summary', TerminalSquare]] as const).map(([id, label, Icon]) => <button role="tab" aria-selected={tab === id} className={tab === id ? 'is-active' : ''} key={id} onClick={() => setTab(id)}><Icon size={14} />{label}</button>)}</div><textarea className="code-editor" spellCheck={false} aria-label={`${tab} viewer`} value={draft?.[tab] ?? ''} readOnly /><div className="editor-status"><span><i className="tone-pass-bg" />Loaded by API</span><span>Read-only summary</span><span>{(draft?.[tab] ?? '').split('\n').length} lines</span></div></section>
    <aside className="render-config panel"><div className="panel-heading"><h2>Render input</h2></div><label className="field"><span>Device from current inventory</span><select className="input" value={deviceId} onChange={(event) => setDeviceId(event.target.value)}>{platformDevices.map((device) => <option key={device.id} value={device.id}>{device.name} · {device.version}{!device.image ? ' · missing image' : ''}</option>)}</select></label><div className="bindings"><span className="eyebrow">Structured render data</span>{Object.entries(bindings).length ? Object.entries(bindings).map(([key, value]) => <div key={key}><code>{key}</code><span>{value}</span></div>) : <p>Select a device and render to resolve data.</p>}</div><button className="btn btn-primary btn-block" disabled={rendering || !deviceId} onClick={render}><Play size={14} />{rendering ? 'Rendering…' : 'Render output'}</button><button className="btn btn-secondary btn-block" onClick={() => setShowWhitespace((value) => !value)}><Eye size={14} />{showWhitespace ? 'Hide' : 'Show'} whitespace</button></aside>
  </div><div className="render-grid"><Blueprint className="render-output"><div className="panel-heading"><div><h2>Rendered CLI</h2><small>{renderError ? '0 bytes · deterministic failure' : output ? `${bytes} bytes · LF${showWhitespace ? ' · whitespace marked' : ''}` : 'Not rendered'}</small></div>{renderError ? <Status tone="error">Render failed</Status> : output ? <Status tone="pass">Rendered</Status> : <Status tone="info">Waiting</Status>}</div>{renderError ? <div className="render-error"><AlertTriangle size={20} /><strong>RENDER FAILED</strong><pre>{renderError}</pre><p>OpenNV refuses to invent required inventory values.</p></div> : <pre className="terminal-output">{rendered || 'Choose a compatible inventory device and select Render output.'}</pre>}</Blueprint><Blueprint className="roundtrip-panel"><div className="panel-heading"><div><h2>Structured synthetic evidence</h2><small>Returned by the render engine alongside CLI; this is not a raw-output parser round trip.</small></div>{output ? <Status tone="pass">Returned</Status> : <Status tone="info">Not run</Status>}</div>{output ? <div className="roundtrip-list">{Object.entries(bindings).map(([field, value]) => <div key={field}><code>{field}</code><span>{value}</span><Status tone="info">value</Status></div>)}</div> : <p className="empty-copy">No structured evidence until a render succeeds.</p>}<div className="fixture-footer"><div><span>{definition?.fixtures.length ?? 0} fixture descriptors reported by this definition</span></div></div></Blueprint></div>
  </div>;
}
