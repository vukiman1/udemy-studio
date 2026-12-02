import type { ReactElement, ReactNode } from 'react'

export enum StatusTone {
  Success = 'success',
  Danger = 'danger',
}

const TONE_CLASSES: Readonly<Record<StatusTone, { readonly badge: string; readonly dot: string }>> =
  {
    [StatusTone.Success]: { badge: 'bg-success-soft text-success', dot: 'bg-success' },
    [StatusTone.Danger]: { badge: 'bg-danger-soft text-danger', dot: 'bg-danger' },
  }

interface StatusBadgeProps {
  readonly tone: StatusTone
  readonly children: ReactNode
}

export function StatusBadge({ tone, children }: StatusBadgeProps): ReactElement {
  const { badge, dot } = TONE_CLASSES[tone]
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-semibold ${badge}`}
    >
      <span className={`size-1.5 rounded-full ${dot}`} aria-hidden="true" />
      {children}
    </span>
  )
}
