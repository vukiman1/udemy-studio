import type { ReactElement } from 'react'
import { CircleAlert, CircleCheck, CircleStop, type LucideIcon } from 'lucide-react'
import type { ArchiveRun, PublishRun } from '../api/types'

type FinishedState = Exclude<PublishRun['state'], 'running'>

interface ResultLook {
  readonly icon: LucideIcon
  readonly box: string
  readonly accent: string
  readonly heading: string
}

const RESULT_LOOKS: Readonly<Record<FinishedState, ResultLook>> = {
  done: {
    icon: CircleCheck,
    box: 'bg-success-soft',
    accent: 'text-success',
    heading: 'Done',
  },
  cancelled: { icon: CircleStop, box: 'bg-page', accent: 'text-muted', heading: 'Stopped' },
  failed: {
    icon: CircleAlert,
    box: 'bg-danger-soft',
    accent: 'text-danger',
    heading: 'Failed',
  },
}

interface TransferResultProps {
  readonly run: ArchiveRun | PublishRun
  readonly state: FinishedState
}

export function TransferResult({ run, state }: TransferResultProps): ReactElement {
  const look = RESULT_LOOKS[state]
  const Icon = look.icon
  return (
    <div className={`flex gap-3 rounded-xl px-4 py-3.5 text-[13px] ${look.box}`}>
      <Icon className={`mt-0.5 size-[18px] shrink-0 ${look.accent}`} aria-hidden="true" />
      <div className="grid gap-0.5">
        <p className={`text-[15px] font-semibold ${look.accent}`}>{look.heading}</p>
        <p className="wrap-anywhere">{detail(run, state)}</p>
      </div>
    </div>
  )
}

function detail(run: ArchiveRun | PublishRun, state: FinishedState): string {
  if (state === 'failed') return run.failure ?? ''
  const verb = 'direction' in run && run.direction === 'download' ? 'downloaded' : 'sent'
  return `${String(run.sentFiles)} ${verb} · ${String(run.skippedFiles)} already there`
}
