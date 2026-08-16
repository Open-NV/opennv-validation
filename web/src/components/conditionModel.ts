import type { ConditionGroup, ConditionNode } from '../api/types';

export const defaultSelector: ConditionGroup = {
  id: 'root', kind: 'group', combinator: 'and', children: [
    { id: 'active', kind: 'rule', field: 'status', operator: 'is', value: 'active' },
    { id: 'roles', kind: 'group', combinator: 'or', children: [
      { id: 'core', kind: 'rule', field: 'role', operator: 'is', value: 'Core' },
      { id: 'distribution', kind: 'rule', field: 'role', operator: 'is', value: 'Distribution' },
    ] },
  ],
};

export function summarizeCondition(node: ConditionNode): string {
  if (node.kind === 'rule') return `${node.field} ${node.operator} ${node.value || '∅'}`;
  const inner = node.children.map(summarizeCondition).join(` ${node.combinator.toUpperCase()} `);
  return `${node.not ? 'NOT ' : ''}(${inner})`;
}
