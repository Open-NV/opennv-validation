import type { Outcome, RunState } from '../api/types';

type Tone = Outcome | RunState | 'healthy' | 'warning' | 'info' | 'draft' | 'verified' | 'supported' | 'partial' | 'raw-only';

export function Status({ tone, children, pulse = false }: { tone: Tone; children?: React.ReactNode; pulse?: boolean }) {
  return <span className={`status status--${tone}`}><span className={`status__dot${pulse ? ' pulse' : ''}`} aria-hidden="true" />{children ?? tone}</span>;
}

export function PlatformBadge({ children }: { children: React.ReactNode }) {
  return <span className="platform-badge">{children}</span>;
}
