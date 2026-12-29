import { useId, type ReactElement, type ReactNode } from 'react'

interface SettingsCardProps {
  readonly title: string
  readonly children: ReactNode
}

export function SettingsCard({ title, children }: SettingsCardProps): ReactElement {
  const titleId = useId()
  return (
    <section
      className="grid gap-5 rounded-[20px] bg-card px-5 pt-7 pb-6 md:px-[30px]"
      aria-labelledby={titleId}
    >
      <h2 id={titleId} className="sr-only">
        {title}
      </h2>
      {children}
    </section>
  )
}
