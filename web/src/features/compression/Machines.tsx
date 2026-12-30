import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Plus } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import {
  addMachine,
  turnOffSharedToken,
  useCompressionMachines,
  useStagedCompressions,
} from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionMachine, CompressionStagedVideo } from '../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { LabeledField } from '../../ui/LabeledField'
import { TEXT_FIELD } from '../../ui/text-field'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { MachineDetail } from './MachineDetail'
import { activeVideo, videoStatus } from './machine-progress'
import { StagedVideos } from './StagedVideos'

const MAX_NAME_LENGTH = 64

export function Machines(): ReactElement | null {
  const machines = useCompressionMachines()
  const staged = useStagedCompressions()
  const queryClient = useQueryClient()
  const refresh = (): Promise<void> =>
    queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines })
  const [openId, setOpenId] = useState<string>()
  const [isAdding, setIsAdding] = useState(false)
  if (machines.data === undefined)
    return machines.isError ? <ErrorText message={machines.error.message} /> : null

  const waiting = staged.data ?? []
  const names = new Set(machines.data.machines.map((machine) => machine.name))
  const orphans = waiting.filter((video) => !names.has(video.machineName))
  const open = machines.data.machines.find((machine) => machine.id === openId)
  if (open !== undefined)
    return (
      <MachineDetail
        key={open.id}
        machine={open}
        hasSharedToken={machines.data.hasSharedToken}
        staged={waiting.filter((video) => video.machineName === open.name)}
        onChange={refresh}
        onBack={() => {
          setOpenId(undefined)
        }}
      />
    )

  return (
    <section className="grid gap-3 text-[13px]" aria-label="Machines">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[15px] font-semibold">Machines</h3>
        {!isAdding && (
          <Button
            size={ButtonSize.Small}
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
          onAdded={async (machine) => {
            await refresh()
            setIsAdding(false)
            setOpenId(machine.id)
          }}
        />
      )}
      {machines.data.machines.length === 0 && !isAdding && (
        <p className="text-muted">Other computers can help compress, several at a time.</p>
      )}
      {machines.data.machines.length > 0 && (
        <ul className="grid gap-1.5">
          {machines.data.machines.map((machine) => (
            <li key={machine.id}>
              <MachineRow
                machine={machine}
                staged={waiting.filter((video) => video.machineName === machine.name)}
                onOpen={() => {
                  setOpenId(machine.id)
                }}
              />
            </li>
          ))}
        </ul>
      )}
      {staged.isError && <ErrorText message={staged.error.message} />}
      {orphans.length > 0 && (
        <div className="grid gap-2">
          <p className="text-muted">From machines removed since:</p>
          <StagedVideos videos={orphans} />
        </div>
      )}
      {machines.data.hasSharedToken && <SharedTokenNote onChange={refresh} />}
    </section>
  )
}

interface AddMachineFormProps {
  readonly onAdded: (machine: CompressionMachine) => Promise<void>
  readonly onCancel: () => void
}

function AddMachineForm({ onAdded, onCancel }: AddMachineFormProps): ReactElement {
  const [name, setName] = useState('')
  const add = useMutation({ mutationFn: addMachine, onSuccess: onAdded })
  return (
    <form
      className="grid gap-2"
      onSubmit={(event) => {
        event.preventDefault()
        add.mutate(name)
      }}
    >
      <LabeledField label="Name of the machine">
        <input
          className={TEXT_FIELD}
          autoComplete="off"
          autoFocus
          maxLength={MAX_NAME_LENGTH}
          placeholder="MacBook Pro"
          value={name}
          onChange={(event) => {
            setName(event.target.value)
          }}
        />
      </LabeledField>
      {add.isError && <ErrorText message={add.error.message} />}
      <div className="flex gap-2">
        <Button
          type="submit"
          size={ButtonSize.Small}
          variant={ButtonVariant.Primary}
          isLoading={add.isPending}
          disabled={add.isPending || name.trim() === ''}
        >
          Add
        </Button>
        <Button size={ButtonSize.Small} variant={ButtonVariant.Ghost} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

interface MachineRowProps {
  readonly machine: CompressionMachine
  readonly staged: readonly CompressionStagedVideo[]
  readonly onOpen: () => void
}

function MachineRow({ machine, staged, onOpen }: MachineRowProps): ReactElement {
  const active = activeVideo(machine)
  return (
    <button
      type="button"
      className="flex w-full items-center gap-3 rounded-lg bg-surface-raised px-3 py-2 text-left hover:brightness-110"
      onClick={onOpen}
    >
      <span className="grid min-w-0 flex-1 gap-1">
        <span className="flex flex-wrap items-center gap-2">
          <span className="font-semibold wrap-anywhere">{machine.name}</span>
          <MachineBadge machine={machine} />
          <span className="text-xs text-muted tabular-nums">{machine.finished} merged</span>
          {staged.length > 0 && (
            <span className="text-xs text-accent-soft tabular-nums">
              {staged.length} waiting to merge
            </span>
          )}
        </span>
        {active !== undefined && (
          <span className="wrap-anywhere text-muted">
            {active.chapter} · {active.lectureTitle} ({videoStatus(active)})
          </span>
        )}
      </span>
      <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden="true" />
    </button>
  )
}

interface SharedTokenNoteProps {
  readonly onChange: () => Promise<void>
}

function SharedTokenNote({ onChange }: SharedTokenNoteProps): ReactElement {
  const turnOff = useMutation({ mutationFn: turnOffSharedToken, onSuccess: onChange })
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
      <p className="min-w-0 flex-1">
        The older token that every machine shared still works. Turn it off once each machine has its
        own; machines still using it then stop.
      </p>
      <Button
        size={ButtonSize.Small}
        variant={ButtonVariant.Ghost}
        isLoading={turnOff.isPending}
        disabled={turnOff.isPending}
        onClick={() => {
          turnOff.mutate()
        }}
      >
        Turn off
      </Button>
      {turnOff.isError && <ErrorText message={turnOff.error.message} />}
    </div>
  )
}
