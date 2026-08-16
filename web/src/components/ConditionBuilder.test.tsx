import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ConditionGroup } from '../api/types';
import { ConditionBuilder } from './ConditionBuilder';

describe('ConditionBuilder', () => {
  it('renders an explicit device-name AST without falling back to another field', () => {
    const selector: ConditionGroup = {
      id: 'inventory-selection',
      kind: 'group',
      combinator: 'and',
      children: [
        { id: 'selected-device-names', kind: 'rule', field: 'name', operator: 'is one of', value: 'junos-04' },
      ],
    };

    render(<ConditionBuilder value={selector} onChange={vi.fn()} />);

    expect(screen.getByRole('combobox', { name: 'Condition field' })).toHaveValue('name');
    expect(screen.getByRole('option', { name: 'Device name', selected: true })).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Condition value' })).toHaveValue('junos-04');
    expect(screen.getByText('(name is one of junos-04)')).toBeInTheDocument();
  });
});
