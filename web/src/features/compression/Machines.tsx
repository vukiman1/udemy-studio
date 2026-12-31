import { ChevronRight, Plus } from 'lucide-react'
import type { ReactElement, ReactNode } from 'react'
import { useCompressionMachines, useStagedCompressions } from '../../api/compression-queries'
import type { CompressionRun } from '../../api/types'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { Button, ButtonSize } from '../../ui/Button'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { ConnectionRequests } from './ConnectionRequests'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { activeVideo } from './machine-progress'

interface MachinesProps {
  readonly run?: CompressionRun
  readonly onOpen: (machineName: string) => void
  readonly onConnect: () => void
}

export function Machines({ run, onOpen, onConnect }: MachinesProps): ReactElement {
  const machines = useCompressionMachines()
  const staged = useStagedCompressions()
  if (machines.data === undefined)
    return machines.isError ? (
      <ErrorText message={machines.error.message} />
    ) : (
      <DialogSkeleton label="Loading machines…" machines={2} />
    )

  const toMerge = new Map<string, number>()
  for (const { machineName } of staged.data ?? [])
    toMerge.set(machineName, (toMerge.get(machineName) ?? 0) + 1)
  const names = new Set(machines.data.machines.map((machine) => machine.name))
  const removed = [...toMerge.keys()].filter((name) => !names.has(name))

  return (
    <section className="grid gap-3" aria-label="Machines">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[15px] font-semibold">Machines</h3>
        <Button size={ButtonSize.Large} icon={Plus} onClick={onConnect}>
          Connect a machine
        </Button>
      </div>
      <ConnectionRequests listed={machines.data} />
      <ul className="grid gap-2.5">
        {run?.current !== undefined && (
          <li className="rounded-2xl bg-surface-raised px-4 py-3.5">
            <RowContent name="This server" video={run.current} />
          </li>
        )}
        {machines.data.machines.map((machine) => (
          <li key={machine.id}>
            <OpenRow
              onOpen={() => {
                onOpen(machine.name)
              }}
            >
              <RowContent
                name={machine.name}
                badge={<MachineBadge machine={machine} />}
                toMerge={toMerge.get(machine.name)}
                video={activeVideo(machine)}
              />
            </OpenRow>
          </li>
        ))}
        {removed.map((name) => (
          <li key={name}>
            <OpenRow
              onOpen={() => {
                onOpen(name)
              }}
            >
              <RowContent
                name={name}
                badge={<StatusBadge tone={StatusTone.Neutral}>Removed</StatusBadge>}
                toMerge={toMerge.get(name)}
              />
            </OpenRow>
          </li>
        ))}
      </ul>
      {staged.isError && <ErrorText message={staged.error.message} />}
    </section>
  )
}

interface OpenRowProps {
  readonly onOpen: () => void
  readonly children: ReactNode
}

function OpenRow({ onOpen, children }: OpenRowProps): ReactElement {
  return (
    <button
      type="button"
      className="flex w-full items-center gap-3 rounded-2xl bg-surface-raised py-3.5 pr-3 pl-4 text-left hover:brightness-110"
      onClick={onOpen}
    >
      {children}
      <ChevronRight className="size-5 shrink-0 text-muted" aria-hidden="true" />
    </button>
  )
}

interface RowContentProps {
  readonly name: string
  readonly badge?: ReactNode
  readonly toMerge?: number | undefined
  readonly video?:
    | {
        readonly lectureTitle: string
        readonly encodedSeconds: number
        readonly lengthSeconds: number
      }
    | undefined
}

function RowContent({ name, badge, toMerge, video }: RowContentProps): ReactElement {
  return (
    <span className="grid min-w-0 flex-1 gap-2">
      <span className="flex flex-wrap items-center gap-2">
        <span className="text-[15px] font-semibold wrap-anywhere">{name}</span>
        {badge}
        {toMerge !== undefined && (
          <span className="rounded-full bg-selected px-2 py-0.5 text-[11px] font-semibold tabular-nums">
            {toMerge} to merge
          </span>
        )}
      </span>
      {video !== undefined && (
        <>
          <span className="flex justify-between gap-3 text-[13px] text-muted">
            <span className="wrap-anywhere">{video.lectureTitle}</span>
            <span className="text-ink tabular-nums">
              {completionPercent(
                Math.min(video.encodedSeconds, video.lengthSeconds),
                video.lengthSeconds,
              )}
              %
            </span>
          </span>
          <ProgressBar
            completed={Math.min(video.encodedSeconds, video.lengthSeconds)}
            total={video.lengthSeconds}
          />
        </>
      )}
    </span>
  )
}
