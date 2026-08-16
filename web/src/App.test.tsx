import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import { api } from './api/client';
import type { Run } from './api/types';

afterEach(() => {
  vi.restoreAllMocks();
});

describe('OpenNV Console', () => {
  it('renders the dashboard and navigates to inventory', async () => {
    const user = userEvent.setup();
    render(<MemoryRouter initialEntries={['/']}><App /></MemoryRouter>);
    expect(await screen.findByRole('heading', { name: 'Overview' })).toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: 'Devices' }));
    expect(await screen.findByRole('heading', { name: 'Devices' })).toBeInTheDocument();
    expect((await screen.findAllByText('Cisco IOS XR')).length).toBeGreaterThan(0);
    expect(screen.getAllByText('Citrix ADC').length).toBeGreaterThan(0);
  });

  it('opens global search with the keyboard and navigates', async () => {
    const user = userEvent.setup();
    render(<MemoryRouter initialEntries={['/']}><App /></MemoryRouter>);
    await screen.findByRole('heading', { name: 'Overview' });
    await user.keyboard('{Meta>}k{/Meta}');
    expect(screen.getByRole('dialog', { name: 'Search OpenNV' })).toBeInTheDocument();
    await user.type(screen.getByRole('textbox', { name: 'Search pages and actions' }), 'emulated');
    await user.click(screen.getByRole('button', { name: /Build emulated output/ }));
    expect(await screen.findByRole('heading', { name: 'OutputFSM Studio' })).toBeInTheDocument();
  });

  it('renders an immediately opened run when evidence collections are temporarily null', async () => {
    const run: Run = {
      id: 'run-immediate', name: 'Immediate run', type: 'command', mode: 'emulated', state: 'queued',
      targets: 1, tasks: 1, completed: 0, pass: 0, fail: 0, error: 0, unknown: 0, unsupported: 0, skipped: 0,
      startedAt: '2026-08-16T01:00:00Z', actor: 'not reported by API', revision: 'test-revision',
      commands: ['show version'], inventorySnapshot: 'snap-immediate', revisionLock: { inventory: 'test-revision' },
      synthetic: false,
    };
    vi.spyOn(api, 'getRun').mockResolvedValue(run);
    vi.spyOn(api, 'getRunEvents').mockResolvedValue(null as unknown as Awaited<ReturnType<typeof api.getRunEvents>>);
    vi.spyOn(api, 'getRunResults').mockResolvedValue({ items: null as unknown as [], total: 0, nextCursor: null });

    render(<MemoryRouter initialEntries={['/runs/run-immediate']}><App /></MemoryRouter>);

    expect(await screen.findByRole('heading', { name: 'Immediate run' })).toBeInTheDocument();
    expect(screen.getByText('No task evidence yet')).toBeInTheDocument();
    expect(screen.getByText('No events reported')).toBeInTheDocument();
  });
});
