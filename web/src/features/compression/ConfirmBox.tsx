import type { ReactElement } from 'react'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'

interface ConfirmBoxProps {
  readonly question: string
  readonly confirmLabel: string
  readonly onConfirm: () => void
  readonly onCancel: () => void
}

export function ConfirmBox({
  question,
  confirmLabel,
  onConfirm,
  onCancel,
}: ConfirmBoxProps): ReactElement {
  return (
    <div
      className="flex flex-wrap items-center justify-end gap-2 rounded-xl bg-button py-2.5 pr-2.5 pl-4"
      role="group"
      aria-label={question}
    >
      <span className="min-w-0 flex-1 basis-60">{question}</span>
      <Button size={ButtonSize.Large} variant={ButtonVariant.Ghost} onClick={onCancel}>
        Cancel
      </Button>
      <Button size={ButtonSize.Large} variant={ButtonVariant.Danger} onClick={onConfirm}>
        {confirmLabel}
      </Button>
    </div>
  )
}
