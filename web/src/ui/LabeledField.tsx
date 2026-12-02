import type { ReactElement, ReactNode } from 'react'

interface LabeledFieldProps {
  readonly label: ReactNode
  readonly children: ReactNode
}

export function LabeledField({ label, children }: LabeledFieldProps): ReactElement {
  return (
    <label className="grid gap-1.5 text-xs font-medium text-muted">
      <span>{label}</span>
      {children}
    </label>
  )
}
