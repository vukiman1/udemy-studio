import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { useMachineEvents } from '../../api/compression-queries'
import type { CompressionMachineEvent } from '../../api/types'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { IconButton } from '../../ui/IconButton'
import { ErrorText } from './ErrorText'
import { formatBytes } from './format'

const EVENTS_PER_PAGE = 10
const TIME_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  day: '2-digit',
  month: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

const LABELS: Readonly<Record<CompressionMachineEvent['kind'], string>> = {
  connected: 'Connected',
  disconnected: 'Disconnected',
  rejected: 'Rejected',
  compressed: 'Compressed',
  skipped: 'Skipped',
  failed: 'Failed',
  merged: 'Merged',
  discarded: 'Discarded',
}

interface MachineHistoryProps {
  readonly machine: string
}

export function MachineHistory({ machine }: MachineHistoryProps): ReactElement | null {
  const events = useMachineEvents(machine)
  const [chosenPage, setPage] = useState(0)
  if (events.isError) return <ErrorText message={events.error.message} />
  if (events.data === undefined || events.data.length === 0) return null
  const pages = Math.ceil(events.data.length / EVENTS_PER_PAGE)
  const page = Math.min(chosenPage, pages - 1)
  const start = page * EVENTS_PER_PAGE
  return (
    <details className="group text-[13px]">
      <summary className="flex cursor-pointer list-none items-center gap-1.5 py-1 font-semibold [&::-webkit-details-marker]:hidden">
        <ChevronRight
          className="size-4 text-muted transition-transform group-open:rotate-90"
          aria-hidden="true"
        />
        History
      </summary>
      <ol className="grid gap-1.5 pt-1.5 pl-[22px]" aria-label="History">
        {events.data.slice(start, start + EVENTS_PER_PAGE).map((event, position) => (
          <li key={start + position} className="flex gap-3">
            <time className="shrink-0 text-muted tabular-nums" dateTime={event.at}>
              {TIME_FORMAT.format(new Date(event.at))}
            </time>
            <span
              className={`min-w-0 wrap-anywhere ${event.kind === 'failed' ? 'text-danger' : ''}`}
            >
              {describe(event)}
            </span>
          </li>
        ))}
      </ol>
      {pages > 1 && (
        <div className="flex items-center justify-end gap-1 text-muted tabular-nums">
          <IconButton
            icon={ChevronLeft}
            label="Newer"
            disabled={page === 0}
            onClick={() => {
              setPage(page - 1)
            }}
          />
          {page + 1} / {pages}
          <IconButton
            icon={ChevronRight}
            label="Older"
            disabled={page === pages - 1}
            onClick={() => {
              setPage(page + 1)
            }}
          />
        </div>
      )}
    </details>
  )
}

function describe(event: CompressionMachineEvent): string {
  const { kind, videos, lectureTitle, reason, bytesBefore, bytesAfter } = event
  const subject = videos === 0 ? '' : ` ${lectureTitle ?? `${String(videos)} videos`}`
  const sizes =
    kind === 'compressed' || kind === 'merged'
      ? ` · ${formatBytes(bytesBefore)} → ${formatBytes(bytesAfter)}`
      : ''
  return `${LABELS[kind]}${subject}${sizes}${reason === undefined ? '' : `: ${reason}`}`
}
