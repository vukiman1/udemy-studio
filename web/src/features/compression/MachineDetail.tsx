import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, KeyRound } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import {
  createMachineToken,
  removeMachine,
  setMergesAutomatically,
  useCompressionMachines,
  useStagedCompressions,
} from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionMachine } from '../../api/types'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { DialogBody, DialogHeader } from '../../app/Dialog'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { Button, ButtonVariant } from '../../ui/Button'
import { IconButton } from '../../ui/IconButton'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { MachineHistory } from './MachineHistory'
import { MachineMenu } from './MachineMenu'
import { activeVideo } from './machine-progress'
import type { OpenMachine } from './Machines'
import { RunCommand } from './RunCommand'
import { StagedVideos } from './StagedVideos'

const SEEN_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  dateStyle: 'medium',
  timeStyle: 'short',
})

interface MachineDetailProps {
  readonly open: OpenMachine
  readonly onBack: () => void
  readonly onClose: () => void
}

export function MachineDetail({ open, onBack, onClose }: MachineDetailProps): ReactElement {
  const machines = useCompressionMachines()
  const staged = useStagedCompressions()
  const [isMenuUseful, setIsMenuUseful] = useState(true)
  const [asked, setAsked] = useState<Question>()
  const machine = machines.data?.machines.find(({ name }) => name === open.name)
  const waiting = (staged.data ?? []).filter(({ machineName }) => machineName === open.name)
  const command = useCommand(machine, open.token)
  const remove = useMutation({
    mutationFn: removeMachine,
    onMutate: () => {
      setIsMenuUseful(false)
    },
    onError: () => {
      setIsMenuUseful(true)
    },
    onSettled: useRefreshMachines(),
  })
  const stopAsking = (): void => {
    setAsked(undefined)
  }

  return (
    <>
      <DialogHeader
        title={open.name}
        detail={
          machine === undefined ? (
            machines.isSuccess && <StatusBadge tone={StatusTone.Neutral}>Removed</StatusBadge>
          ) : (
            <Connection machine={machine} />
          )
        }
        start={<IconButton icon={ChevronLeft} label="All machines" onClick={onBack} />}
        actions={
          machine !== undefined &&
          isMenuUseful && (
            <MachineMenu
              onNewCommand={() => {
                // Only a machine with a token of its own stops when it gets another.
                if (machine.hasToken) setAsked(Question.NewCommand)
                else command.make(machine)
              }}
              onRemove={() => {
                setAsked(Question.Remove)
              }}
            />
          )
        }
        onClose={onClose}
      />
      <DialogBody>
        {machines.isPending && <DialogSkeleton label="Loading machine…" machines={1} />}
        {machine !== undefined && asked === Question.NewCommand && (
          <ConfirmBox
            question="This machine stops until you run the new command on it."
            confirmLabel="Make new command"
            onCancel={stopAsking}
            onConfirm={() => {
              stopAsking()
              command.make(machine)
            }}
          />
        )}
        {machine !== undefined && asked === Question.Remove && (
          <ConfirmBox
            question="Remove this machine? Videos ready to merge stay."
            confirmLabel="Remove"
            onCancel={stopAsking}
            onConfirm={() => {
              stopAsking()
              // Given here so that it is left out once the dialog is closed.
              remove.mutate(machine.id, { onSuccess: onBack })
            }}
          />
        )}
        {command.error !== null && <ErrorText message={command.error.message} />}
        {remove.isError && <ErrorText message={remove.error.message} />}
        {command.token !== undefined && <RunCommand key={command.token} token={command.token} />}
        {machine !== undefined &&
          command.token === undefined &&
          machine.lastSeenAt === undefined && (
            <Button
              className="justify-self-start"
              variant={ButtonVariant.Primary}
              icon={KeyRound}
              isLoading={command.isPending}
              disabled={command.isPending}
              onClick={() => {
                command.make(machine)
              }}
            >
              Create command
            </Button>
          )}
        {machine !== undefined && <MachineWork machine={machine} />}
        <MachineHistory machine={open.name} />
        {staged.isError && <ErrorText message={staged.error.message} />}
        <StagedVideos videos={waiting} />
      </DialogBody>
      {machine !== undefined && (
        <div className="sticky bottom-0 border-t border-line bg-page px-6 py-3 text-sm">
          <MergeAutomatically machine={machine} />
        </div>
      )}
    </>
  )
}

enum Question {
  NewCommand = 'new-command',
  Remove = 'remove',
}

function useRefreshMachines(): () => Promise<void> {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines })
}

interface Command {
  // token is there until the machine connects with it.
  readonly token: string | undefined
  readonly isPending: boolean
  readonly error: Error | null
  readonly make: (machine: CompressionMachine) => void
}

interface MadeToken {
  readonly token: string
  // lastSeenAt is when the machine was last seen before it could use the token.
  readonly lastSeenAt: string | undefined
  // mayUseSharedToken says that being seen again does not prove it uses this token.
  readonly mayUseSharedToken: boolean
}

function useCommand(
  machine: CompressionMachine | undefined,
  firstToken: string | undefined,
): Command {
  const refresh = useRefreshMachines()
  const machines = useCompressionMachines()
  const [made, setMade] = useState<MadeToken | undefined>(
    firstToken === undefined
      ? undefined
      : { token: firstToken, lastSeenAt: undefined, mayUseSharedToken: false },
  )
  const make = useMutation({
    mutationFn: async (target: CompressionMachine): Promise<MadeToken> => {
      const token = await createMachineToken(target.id)
      // The list on screen may be older than the machine's last request with its former token.
      const { data } = await machines.refetch()
      return {
        token,
        lastSeenAt: data?.machines.find(({ id }) => id === target.id)?.lastSeenAt,
        mayUseSharedToken:
          !target.hasToken && target.lastSeenAt !== undefined && data?.hasSharedToken !== false,
      }
    },
    onSuccess: setMade,
    onSettled: refresh,
  })
  const hasConnected =
    made !== undefined && !made.mayUseSharedToken && machine?.lastSeenAt !== made.lastSeenAt
  return {
    token: hasConnected ? undefined : made?.token,
    isPending: make.isPending,
    error: make.error,
    make: make.mutate,
  }
}

interface MachineProps {
  readonly machine: CompressionMachine
}

function Connection({ machine }: MachineProps): ReactElement {
  return (
    <span className="flex flex-wrap items-center gap-2">
      <MachineBadge machine={machine} />
      {!machine.isOnline && machine.lastSeenAt !== undefined && (
        <span className="text-xs">
          Last seen {SEEN_FORMAT.format(new Date(machine.lastSeenAt))}
        </span>
      )}
    </span>
  )
}

function MachineWork({ machine }: MachineProps): ReactElement | null {
  const video = activeVideo(machine)
  if (video === undefined)
    return machine.isOnline ? <p className="text-muted">Waiting for videos</p> : null
  const encoded = Math.min(video.encodedSeconds, video.lengthSeconds)
  return (
    <div className="grid gap-3 rounded-2xl bg-surface-raised p-4">
      <div className="flex items-end justify-between gap-4">
        <div className="grid min-w-0 gap-0.5 wrap-anywhere">
          <p className="text-[13px] text-muted">
            {video.chapter}
            {video.state !== 'encoding' && ` · ${video.state}`}
          </p>
          <p className="text-[17px] leading-snug font-bold">{video.lectureTitle}</p>
        </div>
        <p className="text-2xl leading-none font-bold tabular-nums">
          {completionPercent(encoded, video.lengthSeconds)}%
        </p>
      </div>
      <ProgressBar className="h-2 rounded-full" completed={encoded} total={video.lengthSeconds} />
    </div>
  )
}

function MergeAutomatically({ machine }: MachineProps): ReactElement {
  const change = useMutation({
    mutationFn: (isAutomatic: boolean) => setMergesAutomatically(machine.id, isAutomatic),
    onSuccess: useRefreshMachines(),
  })
  const isOn = change.isPending ? change.variables : machine.mergesAutomatically
  return (
    <div className="grid gap-1">
      <label className="flex cursor-pointer items-center justify-between gap-4 py-1 font-semibold">
        Merge automatically
        <input
          type="checkbox"
          role="switch"
          className="peer sr-only"
          checked={isOn}
          disabled={change.isPending}
          onChange={(event) => {
            change.mutate(event.target.checked)
          }}
        />
        <span
          className={`flex h-7 w-12 shrink-0 items-center rounded-full p-[3px] transition-colors peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-accent ${isOn ? 'justify-end bg-accent' : 'justify-start bg-track'}`}
          aria-hidden="true"
        >
          <span className="size-[22px] rounded-full bg-white shadow-sm" />
        </span>
      </label>
      {change.isError && <ErrorText message={change.error.message} />}
    </div>
  )
}
