import type { ReactElement, RefObject } from 'react'
import { Save } from 'lucide-react'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { InlineCode } from '../../../ui/InlineCode'
import { LabeledField } from '../../../ui/LabeledField'
import { TEXT_FIELD } from '../../../ui/text-field'

const LOCKED_HOST_CLASS =
  'read-only:cursor-default read-only:bg-surface-raised read-only:text-muted'

interface TokenFormProps {
  readonly host: string
  readonly token: string
  readonly isHostLocked: boolean
  readonly isCancelable: boolean
  readonly isSaving: boolean
  readonly canSave: boolean
  readonly hostInputRef: RefObject<HTMLInputElement | null>
  readonly tokenInputRef: RefObject<HTMLInputElement | null>
  readonly onHostChange: (value: string) => void
  readonly onTokenChange: (value: string) => void
  readonly onSubmit: () => void
  readonly onCancel: () => void
}

export function TokenForm({
  host,
  token,
  isHostLocked,
  isCancelable,
  isSaving,
  canSave,
  hostInputRef,
  tokenInputRef,
  onHostChange,
  onTokenChange,
  onSubmit,
  onCancel,
}: TokenFormProps): ReactElement {
  return (
    <form
      className="grid gap-3 rounded-xl border border-line bg-page p-4"
      onSubmit={(event) => {
        event.preventDefault()
        if (canSave) onSubmit()
      }}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <LabeledField label="Udemy site">
          <input
            ref={hostInputRef}
            className={`${TEXT_FIELD} text-ink ${LOCKED_HOST_CLASS}`}
            readOnly={isHostLocked}
            placeholder="tencongty.udemy.com"
            value={host}
            onChange={(event) => {
              onHostChange(event.target.value)
            }}
          />
        </LabeledField>
        <LabeledField
          label={
            <>
              Token <InlineCode>access_token</InlineCode>
            </>
          }
        >
          <input
            ref={tokenInputRef}
            className={`${TEXT_FIELD} font-mono text-ink`}
            type="password"
            autoComplete="off"
            placeholder="Paste the access_token value"
            value={token}
            onChange={(event) => {
              onTokenChange(event.target.value)
            }}
          />
        </LabeledField>
      </div>
      <div className="flex flex-wrap items-center justify-end gap-2">
        {isCancelable && (
          <Button variant={ButtonVariant.Ghost} size={ButtonSize.Large} onClick={onCancel}>
            Cancel
          </Button>
        )}
        <Button
          type="submit"
          variant={ButtonVariant.Primary}
          size={ButtonSize.Large}
          icon={Save}
          isLoading={isSaving}
          disabled={!canSave}
        >
          {isSaving ? 'Checking…' : 'Save token'}
        </Button>
      </div>
    </form>
  )
}
