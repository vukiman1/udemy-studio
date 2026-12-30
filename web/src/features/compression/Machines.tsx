import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Plus } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import {
  addMachine,
  createMachineToken,
  turnOffSharedToken,
  useCompressionMachines,
  useStagedCompressions,
} from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionRun } from '../../api/types'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { TEXT_FIELD } from '../../ui/text-field'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { activeVideo } from './machine-progress'

const MAX_NAME_LENGTH = 64

// OpenMachine is known by its name, since what a removed machine left to merge has nothing else.
export interface OpenMachine {
  readonly name: string
  // token is there right after adding the machine, the only time it can be shown.
  readonly token?: string
}

interface MachinesProps {
  readonly run?: CompressionRun
  readonly onOpen: (machine: OpenMachine) => void
}

export function Machines({ run, onOpen }: MachinesProps): ReactElement {
  const machines = useCompressionMachines()
  const staged = useStagedCompressions()
  const [isAdding, setIsAdding] = useState(false)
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
        {!isAdding && (
          <Button
            size={ButtonSize.Large}
            icon={Plus}
            onClick={() => {
              setIsAdding(true)
            }}
          >
            Add a machine
          </Button>
        )}
      </div>
      {isAdding && (
        <AddMachineForm
          onCancel={() => {
            setIsAdding(false)
          }}
          onAdded={(machine) => {
            setIsAdding(false)
            onOpen(machine)
          }}
        />
      )}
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
                onOpen({ name: machine.name })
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
                onOpen({ name })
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
      {machines.data.hasSharedToken && <SharedToken />}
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

interface AddMachineFormProps {
  readonly onAdded: (machine: OpenMachine) => void
  readonly onCancel: () => void
}

function AddMachineForm({ onAdded, onCancel }: AddMachineFormProps): ReactElement {
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: async (wanted: string): Promise<OpenMachine> => {
      const machine = await addMachine(wanted)
      // Without its token the machine is still there, and its page offers to make one.
      const token = await createMachineToken(machine.id).catch(() => undefined)
      await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines })
      return token === undefined ? { name: machine.name } : { name: machine.name, token }
    },
  })
  return (
    <form
      className="grid gap-2"
      onSubmit={(event) => {
        event.preventDefault()
        // Given here so that it is left out once the dialog is closed.
        add.mutate(name, { onSuccess: onAdded })
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        <input
          className={`${TEXT_FIELD} min-w-0 flex-1 basis-48`}
          aria-label="Name of the machine"
          autoComplete="off"
          autoFocus
          maxLength={MAX_NAME_LENGTH}
          placeholder="Name"
          value={name}
          onChange={(event) => {
            setName(event.target.value)
          }}
        />
        <Button variant={ButtonVariant.Ghost} onClick={onCancel}>
          Cancel
        </Button>
        <Button
          type="submit"
          variant={ButtonVariant.Primary}
          isLoading={add.isPending}
          disabled={add.isPending || name.trim() === ''}
        >
          Add
        </Button>
      </div>
      {add.isError && <ErrorText message={add.error.message} />}
    </form>
  )
}

function SharedToken(): ReactElement {
  const queryClient = useQueryClient()
  const [isAsking, setIsAsking] = useState(false)
  const turnOff = useMutation({
    mutationFn: turnOffSharedToken,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines }),
  })
  if (isAsking)
    return (
      <ConfirmBox
        question="Machines still using the old shared token will stop."
        confirmLabel="Turn off"
        onCancel={() => {
          setIsAsking(false)
        }}
        onConfirm={() => {
          setIsAsking(false)
          turnOff.mutate()
        }}
      />
    )
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
      <span>The old shared token still works</span>
      <Button
        size={ButtonSize.Small}
        variant={ButtonVariant.Ghost}
        isLoading={turnOff.isPending}
        disabled={turnOff.isPending}
        onClick={() => {
          setIsAsking(true)
        }}
      >
        Turn off
      </Button>
      {turnOff.isError && <ErrorText message={turnOff.error.message} />}
    </div>
  )
}
