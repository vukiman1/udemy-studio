import type { ReactElement } from 'react'
import { CircleCheck, RefreshCw, Trash2 } from 'lucide-react'
import type { PastedLogin } from '../../../api/types'
import { DISPLAY_LOCALE } from '../../../app/display-locale'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { InlineCode } from '../../../ui/InlineCode'
import { StatusBadge, StatusTone } from '../../../ui/StatusBadge'

const DATE_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, { dateStyle: 'medium' })

interface SavedTokenRowProps {
  readonly saved: PastedLogin
  readonly isLive: boolean | undefined
  readonly isChecking: boolean
  readonly isCheckDisabled: boolean
  readonly isDeleting: boolean
  readonly isDeleteDisabled: boolean
  readonly onCheck: () => void
  readonly onReplace: () => void
  readonly onDelete: () => void
}

export function SavedTokenRow({
  saved,
  isLive,
  isChecking,
  isCheckDisabled,
  isDeleting,
  isDeleteDisabled,
  onCheck,
  onReplace,
  onDelete,
}: SavedTokenRowProps): ReactElement {
  return (
    <li className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-line bg-page px-4 py-3">
      <div className="grid min-w-0 gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-semibold wrap-anywhere text-ink">{saved.host}</span>
          <span className="text-xs text-muted">{saved.userName}</span>
          {isLive !== undefined && (
            <StatusBadge tone={isLive ? StatusTone.Success : StatusTone.Danger}>
              {isLive ? 'Live' : 'Expired'}
            </StatusBadge>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted">
          <InlineCode>{saved.preview}</InlineCode>
          <span>Saved {DATE_FORMAT.format(new Date(saved.savedAt))}</span>
        </div>
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-1.5">
        <Button
          variant={ButtonVariant.Secondary}
          size={ButtonSize.Small}
          icon={CircleCheck}
          isLoading={isChecking}
          disabled={isCheckDisabled}
          onClick={onCheck}
        >
          {isChecking ? 'Checking…' : 'Check'}
        </Button>
        <Button
          variant={ButtonVariant.Ghost}
          size={ButtonSize.Small}
          icon={RefreshCw}
          onClick={onReplace}
        >
          Replace
        </Button>
        <Button
          variant={ButtonVariant.Danger}
          size={ButtonSize.Small}
          icon={Trash2}
          isLoading={isDeleting}
          disabled={isDeleteDisabled}
          onClick={onDelete}
        >
          {isDeleting ? 'Deleting…' : 'Delete'}
        </Button>
      </div>
    </li>
  )
}
