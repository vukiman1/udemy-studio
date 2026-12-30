import { useMutation } from '@tanstack/react-query'
import { ArrowLeft, KeyRound, Trash2 } from 'lucide-react'
import type { ReactElement } from 'react'
import {
  createMachineToken,
  removeMachine,
  setMergesAutomatically,
} from '../../api/compression-queries'
import type { CompressionMachine, CompressionStagedVideo } from '../../api/types'
import { DISPLAY_LOCALE } from '../../app/display-locale'
import { ProgressBar } from '../../app/ProgressBar'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { ConfirmedButton } from './ConfirmedButton'
import { ErrorText } from './ErrorText'
import { formatBytes } from './format'
import { MachineBadge } from './MachineBadge'
import { activeVideo, videoStatus } from './machine-progress'
import { RunCommand } from './RunCommand'
import { StagedVideos } from './StagedVideos'

const SEEN_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  dateStyle: 'medium',
  timeStyle: 'short',
})

interface MachineDetailProps {
  readonly machine: CompressionMachine
  readonly hasSharedToken: boolean
  readonly staged: readonly CompressionStagedVideo[]
  readonly onChange: () => Promise<void>
  readonly onBack: () => void
}

export function MachineDetail({
  machine,
  hasSharedToken,
  staged,
  onChange,
  onBack,
}: MachineDetailProps): ReactElement {
  const token = useMutation({
    mutationFn: () => createMachineToken(machine.id),
    onSuccess: onChange,
  })
  const remove = useMutation({
    mutationFn: () => removeMachine(machine.id),
    onSuccess: async () => {
      await onChange()
      onBack()
    },
  })
  return (
    <section className="grid gap-3 text-[13px]" aria-label={`Machine ${machine.name}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size={ButtonSize.Small}
          variant={ButtonVariant.Ghost}
          icon={ArrowLeft}
          onClick={onBack}
        >
          Machines
        </Button>
        <h3 className="text-[15px] font-semibold wrap-anywhere">{machine.name}</h3>
        <MachineBadge machine={machine} />
      </div>
      <MachineWork machine={machine} />
      <StagedVideos videos={staged} />
      <MergeAutomatically machine={machine} onChange={onChange} />
      {token.data !== undefined && <RunCommand token={token.data} />}
      {token.isError && <ErrorText message={token.error.message} />}
      <div className="grid gap-2 border-t border-line pt-3">
        <p className="text-xs text-muted">{tokenNote(machine, hasSharedToken)}</p>
        <div className="flex flex-wrap items-center gap-2">
          {machine.hasToken ? (
            <ConfirmedButton
              label="New token"
              icon={KeyRound}
              question="Stop this machine until it runs the new command?"
              confirmLabel="Make new token"
              isPending={token.isPending}
              onConfirm={() => {
                token.mutate()
              }}
            />
          ) : (
            <Button
              size={ButtonSize.Small}
              variant={ButtonVariant.Primary}
              icon={KeyRound}
              isLoading={token.isPending}
              disabled={token.isPending}
              onClick={() => {
                token.mutate()
              }}
            >
              Create token
            </Button>
          )}
          <ConfirmedButton
            label="Remove"
            icon={Trash2}
            question={removalQuestion(machine)}
            confirmLabel="Remove machine"
            isPending={remove.isPending}
            onConfirm={() => {
              remove.mutate()
            }}
          />
        </div>
        {remove.isError && <ErrorText message={remove.error.message} />}
      </div>
    </section>
  )
}

function tokenNote({ hasToken, lastSeenAt }: CompressionMachine, hasSharedToken: boolean): string {
  if (hasToken)
    return 'A new token stops the script running on this machine until you run the new command there. Other machines are not affected.'
  if (lastSeenAt !== undefined && hasSharedToken)
    return 'This machine still uses the older shared token. Create one of its own, then run the new command there when convenient.'
  return 'Create a token to get the command that connects this machine.'
}

interface MachineWorkProps {
  readonly machine: CompressionMachine
}

function MachineWork({ machine }: MachineWorkProps): ReactElement {
  const active = activeVideo(machine)
  const waiting = machine.videos.filter((video) => video !== active)
  return (
    <>
      {active !== undefined && (
        <div className="grid gap-1.5">
          <p className="flex items-baseline justify-between gap-3">
            <span className="wrap-anywhere">
              {active.chapter} · {active.lectureTitle}
            </span>
            <span className="shrink-0 text-muted tabular-nums">{videoStatus(active)}</span>
          </p>
          {active.state === 'encoding' && (
            <ProgressBar
              completed={Math.min(active.encodedSeconds, active.lengthSeconds)}
              total={active.lengthSeconds}
            />
          )}
        </div>
      )}
      {waiting.length > 0 && (
        <details>
          <summary className="cursor-pointer text-muted">
            Next on this machine: {waiting.length}
          </summary>
          <ul className="mt-1.5 grid gap-1 text-muted">
            {waiting.map((video) => (
              <li key={`${video.chapter}/${video.lectureTitle}`} className="wrap-anywhere">
                {video.lectureTitle}
                {video.state !== 'waiting' && ` (${videoStatus(video)})`}
              </li>
            ))}
          </ul>
        </details>
      )}
      {active === undefined && machine.isOnline && (
        <p className="text-muted">Connected and waiting for videos.</p>
      )}
      <p className="text-xs text-muted tabular-nums">
        {machine.finished === 0
          ? 'Nothing merged yet'
          : `${String(machine.finished)} merged: ${formatBytes(machine.bytesBefore)} → ${formatBytes(machine.bytesAfter)}`}
        {!machine.isOnline &&
          machine.lastSeenAt !== undefined &&
          ` · last seen ${SEEN_FORMAT.format(new Date(machine.lastSeenAt))}`}
      </p>
    </>
  )
}

function removalQuestion(machine: CompressionMachine): string {
  const question =
    machine.videos.length > 0
      ? 'Remove it and give its videos to the others?'
      : 'Remove this machine?'
  return machine.hasToken
    ? question
    : `${question} It comes back if it still uses the shared token.`
}

interface MergeAutomaticallyProps {
  readonly machine: CompressionMachine
  readonly onChange: () => Promise<void>
}

function MergeAutomatically({ machine, onChange }: MergeAutomaticallyProps): ReactElement {
  const change = useMutation({
    mutationFn: (isAutomatic: boolean) => setMergesAutomatically(machine.id, isAutomatic),
    onSuccess: onChange,
  })
  return (
    <div className="grid gap-1">
      <label className="flex items-start gap-2">
        <input
          type="checkbox"
          className="mt-0.5"
          checked={change.isPending ? change.variables : machine.mergesAutomatically}
          disabled={change.isPending}
          onChange={(event) => {
            change.mutate(event.target.checked)
          }}
        />
        <span>
          Merge automatically
          <span className="block text-xs text-muted">
            Its next videos replace the originals as soon as the server has checked them.
          </span>
        </span>
      </label>
      {change.isError && <ErrorText message={change.error.message} />}
    </div>
  )
}
