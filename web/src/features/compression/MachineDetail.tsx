import { useMutation } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import {
  removeMachine,
  setMergesAutomatically,
  useCompressionMachines,
  useStagedCompressions,
} from '../../api/compression-queries'
import type { CompressionMachine, CompressionMachineVideo } from '../../api/types'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { DialogBody, DialogHeader } from '../../app/Dialog'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { IconButton } from '../../ui/IconButton'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { Switch } from '../../ui/Switch'
import { ErrorText } from './ErrorText'
import { MachineBadge } from './MachineBadge'
import { MachineHistory } from './MachineHistory'
import { MachineMenu } from './MachineMenu'
import { describeHost, describeLoad } from './describe-host'
import { activeVideos } from './machine-progress'
import { StagedVideos } from './StagedVideos'
import { useRefreshMachines } from './use-refresh-machines'

const SEEN_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  dateStyle: 'medium',
  timeStyle: 'short',
})

interface MachineDetailProps {
  readonly name: string
  readonly onBack: () => void
  readonly onClose: () => void
}

export function MachineDetail({ name, onBack, onClose }: MachineDetailProps): ReactElement {
  const machines = useCompressionMachines()
  const staged = useStagedCompressions()
  const [isMenuUseful, setIsMenuUseful] = useState(true)
  const [isRemoving, setIsRemoving] = useState(false)
  const machine = machines.data?.machines.find((listed) => listed.name === name)
  const waiting = (staged.data ?? []).filter(({ machineName }) => machineName === name)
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
        title={name}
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
        {remove.isError && <ErrorText message={remove.error.message} />}
        {machine !== undefined && <MachineWork machine={machine} />}
        <MachineHistory machine={name} />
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
      {machine.host !== undefined && <span className="text-xs">{describeHost(machine.host)}</span>}
    </span>
  )
}

function MachineWork({ machine }: MachineProps): ReactElement | null {
  const videos = activeVideos(machine)
  if (videos.length === 0)
    return machine.isOnline ? <p className="text-muted">Waiting for videos</p> : null
  return (
    <div className="grid gap-2.5">
      <ul className="grid gap-2.5">
        {videos.map((video) => (
          <li key={`${video.courseId}/${video.chapter}/${video.lectureTitle}`}>
            <VideoWork video={video} />
          </li>
        ))}
      </ul>
      {machine.load !== undefined && (
        <p className="text-[13px] text-muted tabular-nums">{describeLoad(machine.load)}</p>
      )}
    </div>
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
  return (
    <div className="grid gap-1">
      <Switch
        label="Merge automatically"
        isOn={change.isPending ? change.variables : machine.mergesAutomatically}
        isDisabled={change.isPending}
        onChange={change.mutate}
      />
      {change.isError && <ErrorText message={change.error.message} />}
    </div>
  )
}
