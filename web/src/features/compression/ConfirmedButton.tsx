import type { LucideIcon } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'

interface ConfirmedButtonProps {
  readonly label: string
  readonly icon: LucideIcon
  readonly question: string
  readonly confirmLabel: string
  readonly isPending: boolean
  readonly variant?: ButtonVariant
  readonly onConfirm: () => void
}

export function ConfirmedButton({
  label,
  icon,
  question,
  confirmLabel,
  isPending,
  variant = ButtonVariant.Secondary,
  onConfirm,
}: ConfirmedButtonProps): ReactElement {
  const [isAsking, setIsAsking] = useState(false)
  if (!isAsking)
    return (
      <Button
        size={ButtonSize.Small}
        variant={variant}
        icon={icon}
        isLoading={isPending}
        disabled={isPending}
        onClick={() => {
          setIsAsking(true)
        }}
      >
        {label}
      </Button>
    )
  return (
    <div className="flex flex-wrap items-center gap-2" role="group" aria-label={question}>
      <span>{question}</span>
      <Button
        size={ButtonSize.Small}
        variant={ButtonVariant.Danger}
        onClick={() => {
          setIsAsking(false)
          onConfirm()
        }}
      >
        {confirmLabel}
      </Button>
      <Button
        size={ButtonSize.Small}
        variant={ButtonVariant.Ghost}
        onClick={() => {
          setIsAsking(false)
        }}
      >
        Cancel
      </Button>
    </div>
  )
}
