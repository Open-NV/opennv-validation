import { AlertTriangle, DatabaseZap, LoaderCircle, RotateCcw } from 'lucide-react';

export function LoadingState({ label = 'Loading data…' }: { label?: string }) {
  return <div className="state-panel" role="status"><LoaderCircle className="spin" size={22} /><strong>{label}</strong><span>Resolving the current revision and evidence.</span></div>;
}

export function ErrorState({ error, onRetry }: { error: Error; onRetry: () => void }) {
  return <div className="state-panel state-panel--error" role="alert"><AlertTriangle size={22} /><strong>Could not load this view</strong><span>{error.message}</span><button className="btn btn-secondary" onClick={onRetry}><RotateCcw size={14} />Retry</button></div>;
}

export function EmptyState({ title, body, action }: { title: string; body: string; action?: React.ReactNode }) {
  return <div className="state-panel"><DatabaseZap size={22} /><strong>{title}</strong><span>{body}</span>{action}</div>;
}
