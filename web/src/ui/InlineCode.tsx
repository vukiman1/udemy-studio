import type { ReactElement, ReactNode } from 'react'

interface InlineCodeProps {
  readonly children: ReactNode
}

export function InlineCode({ children }: InlineCodeProps): ReactElement {
  return (
    <code className="rounded bg-surface-raised px-1.5 py-0.5 font-mono text-[11px] text-ink/80">
      {children}
    </code>
  )
}
