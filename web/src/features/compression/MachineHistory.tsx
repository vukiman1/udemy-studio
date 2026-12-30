import type { ReactElement } from 'react'
import { useMachineEvents } from '../../api/compression-queries'
import type { CompressionMachineEvent } from '../../api/types'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { ErrorText } from './ErrorText'
import { formatBytes } from './format'

const TIME_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  day: '2-digit',
  month: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

const LABELS: Readonly<Record<CompressionMachineEvent['kind'], string>> = {
  connected: 'Connected',
  disconnected: 'Disconnected',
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
  if (events.isError) return <ErrorText message={events.error.message} />
  if (events.data === undefined || events.data.length === 0) return null
  return (
    <section className="grid gap-2" aria-label="History">
      <h3 className="text-[15px] font-semibold">History</h3>
      <ol className="max-h-64 divide-y divide-line overflow-y-auto border-y border-line text-[13px]">
        {events.data.map((event, position) => (
          <li
            // Newest first, so counting from the end keeps each event's key as others arrive.
            key={`${event.at}-${event.kind}-${event.lectureTitle ?? ''}-${String(events.data.length - position)}`}
            className="flex gap-3 py-2"
          >
            <time className="w-24 shrink-0 text-muted tabular-nums" dateTime={event.at}>
              {TIME_FORMAT.format(new Date(event.at))}
            </time>
            <span className="min-w-0 flex-1 wrap-anywhere">
              <span className={event.kind === 'failed' ? 'text-danger' : undefined}>
                {LABELS[event.kind]}
              </span>
              {event.videos > 0 && ` ${event.lectureTitle ?? `${String(event.videos)} videos`}`}
              {event.reason !== undefined && (
                <span className="block text-muted">{event.reason}</span>
              )}
            </span>
            {(event.kind === 'compressed' || event.kind === 'merged') && (
              <span className="shrink-0 text-muted tabular-nums">
                {formatBytes(event.bytesBefore)} → {formatBytes(event.bytesAfter)}
              </span>
            )}
          </li>
        ))}
      </ol>
    </section>
  )
}
