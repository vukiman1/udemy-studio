import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, Clock, Plug } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import {
  removeMachine,
  setMergesAutomatically,
  useCompressionMachines,
  useStagedCompressions,
} from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionMachine, CompressionMachineVideo } from '../../api/types'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { DialogBody, DialogHeader } from '../../app/Dialog'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { Button, ButtonVariant } from '../../ui/Button'
import { IconButton } from '../../ui/IconButton'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { ConnectionRequest } from './ConnectionRequest'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { MachineHistory } from './MachineHistory'
import { MachineMenu } from './MachineMenu'
import { activeVideos } from './machine-progress'
import type { OpenMachine } from './Machines'
import { RunCommand } from './RunCommand'
import { StagedVideos } from './StagedVideos'
import { useMachineCommand } from './use-machine-command'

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
  const [isRemoving, setIsRemoving] = useState(false)
  const machine = machines.data?.machines.find(({ name }) => name === open.name)
  const waiting = (staged.data ?? []).filter(({ machineName }) => machineName === open.name)
  const command = useMachineCommand(machine, open.command)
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
              onNewCommand={command.make}
              onRemove={() => {
                setIsRemoving(true)
              }}
            />
          )
        }
        onClose={onClose}
      />
      <DialogBody>
        {machines.isPending && <DialogSkeleton label="Loading machine…" machines={1} />}
        {machine !== undefined && isRemoving && (
          <ConfirmBox
            question="Remove this machine? Videos ready to merge stay."
            confirmLabel="Remove"
            onCancel={() => {
              setIsRemoving(false)
            }}
            onConfirm={() => {
              setIsRemoving(false)
              // Given here so that it is left out once the dialog is closed.
              remove.mutate(machine.id, { onSuccess: onBack })
            }}
          />
        )}
        {command.error !== null && <ErrorText message={command.error.message} />}
        {remove.isError && <ErrorText message={remove.error.message} />}
        {machine !== undefined && <Connect machine={machine} command={command} />}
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

function useRefreshMachines(): () => Promise<void> {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines })
}

interface ConnectProps {
  readonly machine: CompressionMachine
  readonly command: ReturnType<typeof useMachineCommand>
}

function Connect({ machine, command }: ConnectProps): ReactElement | null {
  if (machine.request !== undefined)
    return <ConnectionRequest title="Allow this machine?" request={machine.request} />
  if (command.usable !== undefined)
    return <RunCommand key={command.usable.token} {...command.usable} />
  if (command.hasExpired)
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-page py-3 pr-3 pl-4">
        <span className="flex items-center gap-2 text-danger">
          <Clock className="size-[17px]" aria-hidden="true" />
          Command expired
        </span>
        <ConnectButton label="New command" command={command} />
      </div>
    )
  if (machine.isOnline) return null
  return <ConnectButton label="Connect" command={command} />
}

interface ConnectButtonProps {
  readonly label: string
  readonly command: ConnectProps['command']
}

function ConnectButton({ label, command }: ConnectButtonProps): ReactElement {
  return (
    <Button
      className="justify-self-start"
      variant={ButtonVariant.Primary}
      icon={Plug}
      isLoading={command.isPending}
      disabled={command.isPending}
      onClick={command.make}
    >
      {label}
    </Button>
  )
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
  const videos = activeVideos(machine)
  if (videos.length === 0)
    return machine.isOnline ? <p className="text-muted">Waiting for videos</p> : null
  return (
    <ul className="grid gap-2.5">
      {videos.map((video) => (
        <li key={`${video.courseId}/${video.chapter}/${video.lectureTitle}`}>
          <VideoWork video={video} />
        </li>
      ))}
    </ul>
  )
}

interface VideoWorkProps {
  readonly video: CompressionMachineVideo
}

function VideoWork({ video }: VideoWorkProps): ReactElement {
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
