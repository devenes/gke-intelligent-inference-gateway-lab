import React from 'react';
import type { ObservationKind } from '../types';

interface ObservationBadgeProps {
  kind: ObservationKind;
  compact?: boolean;
  title?: string;
}

const BADGE_CONFIG: Record<
  ObservationKind,
  { label: string; className: string; defaultTooltip: string }
> = {
  observed: {
    label: 'Observed',
    className:
      'bg-emerald-500/15 text-emerald-300 border-emerald-500/40',
    defaultTooltip:
      'Direct value from an HTTP response header, Kubernetes status, or trace span',
  },
  measured: {
    label: 'Measured',
    className: 'bg-sky-500/15 text-sky-300 border-sky-500/40',
    defaultTooltip:
      'Timed directly by the Observer API client across the live request stream',
  },
  derived: {
    label: 'Derived',
    className: 'bg-indigo-500/15 text-indigo-300 border-indigo-500/40',
    defaultTooltip:
      'Computed deterministically from observed inputs or upstream scorer formulas',
  },
  aggregate: {
    label: 'Aggregate',
    className: 'bg-amber-500/15 text-amber-300 border-amber-500/40',
    defaultTooltip:
      'Prometheus counter or gauge scraped from vLLM or EPP /metrics',
  },
  unavailable: {
    label: 'Unavailable',
    className: 'bg-slate-700/40 text-slate-400 border-slate-600/50',
    defaultTooltip:
      'Metric not exposed by upstream component for this request',
  },
  simulated: {
    label: 'Simulated (Mock Mode)',
    className: 'bg-rose-500/20 text-rose-300 border-rose-500/50',
    defaultTooltip:
      'Local mock mode enabled explicitly via GIIGL_MOCK_MODE=true',
  },
};

export const ObservationBadge: React.FC<ObservationBadgeProps> = ({
  kind,
  compact = false,
  title,
}) => {
  const cfg = BADGE_CONFIG[kind] ?? BADGE_CONFIG.unavailable;
  return (
    <span
      title={title ?? cfg.defaultTooltip}
      data-testid={`provenance-badge-${kind}`}
      className={`inline-flex items-center gap-1 rounded-md border font-mono uppercase tracking-wider ${
        compact ? 'px-1.5 py-0.5 text-[10px]' : 'px-2 py-0.5 text-[11px]'
      } ${cfg.className}`}
    >
      <span className="h-1.5 w-1.5 rounded-full bg-current opacity-80" />
      {cfg.label}
    </span>
  );
};
