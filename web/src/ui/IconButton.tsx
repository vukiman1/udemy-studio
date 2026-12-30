import type { LucideIcon } from 'lucide-react'
import type { ButtonHTMLAttributes, ReactElement } from 'react'

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  readonly icon: LucideIcon
  readonly label: string
}

export function IconButton({ icon: Icon, label, ...attributes }: IconButtonProps): ReactElement {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className="grid size-10 shrink-0 place-items-center rounded-[10px] bg-transparent p-0 text-muted not-disabled:hover:bg-ink/7 not-disabled:hover:text-ink"
      {...attributes}
    >
      <Icon className="size-5" aria-hidden="true" />
    </button>
  )
}
