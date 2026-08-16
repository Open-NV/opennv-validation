import { describe, expect, it } from 'vitest';
import type { ConditionGroup } from '../api/types';
import { defaultSelector, summarizeCondition } from './conditionModel';

describe('condition model', () => {
  it('serializes nested AND and OR groups without losing grouping', () => {
    expect(summarizeCondition(defaultSelector)).toBe('(status is active AND (role is Core OR role is Distribution))');
  });

  it('preserves explicit negation', () => {
    const selector: ConditionGroup = {
      id: 'root', kind: 'group', combinator: 'and', not: true,
      children: [{ id: 'freeze', kind: 'rule', field: 'maintenance_freeze', operator: 'is', value: 'true' }],
    };
    expect(summarizeCondition(selector)).toBe('NOT (maintenance_freeze is true)');
  });
});
