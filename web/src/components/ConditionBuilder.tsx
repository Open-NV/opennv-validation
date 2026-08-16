import { Braces, GripVertical, Plus, Trash2 } from 'lucide-react';
import type { ConditionGroup, ConditionNode, ConditionRule } from '../api/types';

const fields = [
  ['name', 'Device name'],
  ['status', 'Status'],
  ['platform', 'Platform'],
  ['role', 'Role'],
  ['site', 'Site'],
  ['region', 'Region'],
  ['tag', 'Tag'],
  ['software_version', 'Software version'],
  ['maintenance_freeze', 'Maintenance freeze'],
] as const;
const operators = ['is', 'is not', 'is one of', 'contains', 'starts with', 'exists', 'greater than'];
const uid = () => Math.random().toString(36).slice(2, 9);

import { summarizeCondition } from './conditionModel';

function updateNode(root: ConditionGroup, id: string, updater: (node: ConditionNode) => ConditionNode | null): ConditionGroup {
  const visit = (node: ConditionNode): ConditionNode | null => {
    if (node.id === id) return updater(node);
    if (node.kind === 'rule') return node;
    return { ...node, children: node.children.map(visit).filter((child): child is ConditionNode => child !== null) };
  };
  return visit(root) as ConditionGroup;
}

function RuleRow({ rule, root, onChange, depth }: { rule: ConditionRule; root: ConditionGroup; onChange: (root: ConditionGroup) => void; depth: number }) {
  const patch = (field: keyof ConditionRule, value: string) => onChange(updateNode(root, rule.id, (node) => ({ ...node, [field]: value }) as ConditionRule));
  return <div className="condition-rule" style={{ '--depth': depth } as React.CSSProperties}>
    <GripVertical size={14} aria-hidden className="drag-handle" />
    <select className="input" aria-label="Condition field" value={rule.field} onChange={(event) => patch('field', event.target.value)}>{fields.map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select>
    <select className="input" aria-label="Condition operator" value={rule.operator} onChange={(event) => patch('operator', event.target.value)}>{operators.map((operator) => <option key={operator}>{operator}</option>)}</select>
    <input className="input" aria-label="Condition value" value={rule.value} disabled={rule.operator === 'exists'} onChange={(event) => patch('value', event.target.value)} />
    <button className="btn btn-icon" aria-label="Remove condition" onClick={() => onChange(updateNode(root, rule.id, () => null))}><Trash2 size={14} /></button>
  </div>;
}

function Group({ group, root, onChange, depth = 0, isRoot = false }: { group: ConditionGroup; root: ConditionGroup; onChange: (root: ConditionGroup) => void; depth?: number; isRoot?: boolean }) {
  const addRule = () => onChange(updateNode(root, group.id, (node) => ({ ...node, children: [...(node as ConditionGroup).children, { id: uid(), kind: 'rule', field: 'platform', operator: 'is', value: 'cisco_iosxe' }] }) as ConditionGroup));
  const addGroup = () => onChange(updateNode(root, group.id, (node) => ({ ...node, children: [...(node as ConditionGroup).children, { id: uid(), kind: 'group', combinator: 'or', children: [{ id: uid(), kind: 'rule', field: 'site', operator: 'is', value: '' }] }] }) as ConditionGroup));
  const patchGroup = (patch: Partial<ConditionGroup>) => onChange(updateNode(root, group.id, (node) => ({ ...node, ...patch }) as ConditionGroup));
  return <fieldset className="condition-group">
    <legend className="sr-only">{group.combinator === 'and' ? 'All conditions' : 'Any condition'} group</legend>
    <div className="condition-group__head">
      <Braces size={15} aria-hidden />
      <span>Match</span>
      <div className="seg" aria-label="Group logic">
        <button className={`seg-opt${group.combinator === 'and' ? ' is-active' : ''}`} onClick={() => patchGroup({ combinator: 'and' })}>ALL</button>
        <button className={`seg-opt${group.combinator === 'or' ? ' is-active' : ''}`} onClick={() => patchGroup({ combinator: 'or' })}>ANY</button>
      </div>
      <label className="check-label"><input type="checkbox" checked={Boolean(group.not)} onChange={(event) => patchGroup({ not: event.target.checked })} /> NOT</label>
      <span className="condition-group__line" />
      <button className="btn btn-ghost" onClick={addRule}><Plus size={13} />Rule</button>
      <button className="btn btn-ghost" onClick={addGroup}><Plus size={13} />Group</button>
      {!isRoot && <button className="btn btn-icon" aria-label="Remove group" onClick={() => onChange(updateNode(root, group.id, () => null))}><Trash2 size={14} /></button>}
    </div>
    <div className="condition-group__body">
      {group.children.map((node) => node.kind === 'rule'
        ? <RuleRow key={node.id} rule={node} root={root} onChange={onChange} depth={depth} />
        : <Group key={node.id} group={node} root={root} onChange={onChange} depth={depth + 1} />)}
      {group.children.length === 0 && <div className="condition-empty">No rules. Add a rule or nested group.</div>}
    </div>
  </fieldset>;
}

export function ConditionBuilder({ value, onChange }: { value: ConditionGroup; onChange: (value: ConditionGroup) => void }) {
  return <div className="condition-builder"><Group group={value} root={value} onChange={onChange} isRoot /><div className="condition-preview"><span>Resolved expression</span><code>{summarizeCondition(value)}</code></div></div>;
}
