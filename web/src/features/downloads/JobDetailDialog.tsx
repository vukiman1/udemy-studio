import { useState, type ReactElement } from 'react'
import { Check, ChevronRight, CircleAlert, LoaderCircle, Minus } from 'lucide-react'
import { useJobDetail } from '../../api/download-queries'
import type { Job, JobDetail } from '../../api/types'
import { Dialog, DialogBody, DialogFooter } from '../../app/Dialog'
import { formatRoughDuration } from '../../app/rough-duration'
import { Button, ButtonVariant } from '../../ui/Button'
import { toggled } from '../../ui/toggled'

const LECTURE_STATE = {
  active: 'active',
  done: 'done',
  skipped: 'skipped',
  failed: 'failed',
} as const

const FINISHED_STATES: readonly string[] = [LECTURE_STATE.done, LECTURE_STATE.skipped]

// A chapter being downloaded opens by itself, and a click flips whatever it would have done.
function isChapterOpen(hasActiveLecture: boolean, wasToggled: boolean): boolean {
  return hasActiveLecture ? !wasToggled : wasToggled
}

interface JobDetailDialogProps {
  readonly job: Job
  readonly onClose: () => void
}

export function JobDetailDialog({ job, onClose }: JobDetailDialogProps): ReactElement {
  const detail = useJobDetail(job.id, job.status)
  return (
    <Dialog
      label={`Download detail: ${job.progress.courseTitle || job.courseUrl}`}
      onClose={onClose}
    >
      <DialogBody>
        {detail.data !== undefined && <ChapterStates detail={detail.data} />}
        {detail.isPending && (
          <p className="flex items-center gap-2 text-muted">
            <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
            Loading…
          </p>
        )}
        {detail.isError && (
          <p className="text-[13px] text-danger" role="alert">
            {detail.error.message}
          </p>
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant={ButtonVariant.Ghost} onClick={onClose}>
          Close
        </Button>
      </DialogFooter>
    </Dialog>
  )
}

interface ChapterStatesProps {
  readonly detail: JobDetail
}

function ChapterStates({ detail }: ChapterStatesProps): ReactElement {
  const [opened, setOpened] = useState<ReadonlySet<number>>(new Set())
  return (
    <ul className="m-0 grid max-h-96 [scrollbar-width:thin] list-none gap-1 overflow-y-auto rounded-xl bg-page p-1.5">
      {detail.chapters.map((chapter) => {
        const doneCount = chapter.lectures.filter((lecture) =>
          FINISHED_STATES.includes(lecture.state),
        ).length
        const hasActive = chapter.lectures.some((lecture) => lecture.state === LECTURE_STATE.active)
        const isOpen = isChapterOpen(hasActive, opened.has(chapter.index))
        return (
          <li key={chapter.index}>
            <button
              type="button"
              aria-expanded={isOpen}
              className="flex w-full items-center gap-2 rounded-lg bg-transparent px-2 py-1.5 text-left text-[13px] hover:bg-ink/5"
              onClick={() => {
                setOpened(toggled(opened, chapter.index))
              }}
            >
              <ChevronRight
                className={`size-4 shrink-0 text-muted transition-transform ${isOpen ? 'rotate-90' : ''}`}
                aria-hidden="true"
              />
              <span className="min-w-0 flex-1 truncate">{chapter.dir}</span>
              <span className="shrink-0 text-xs text-muted tabular-nums">
                {doneCount}/{chapter.lectures.length}
              </span>
            </button>
            {isOpen && (
              <ul className="m-0 grid list-none gap-0.5 py-1 pr-2 pl-9">
                {chapter.lectures.map((lecture) => (
                  <li key={lecture.number} className="flex items-center gap-2 text-xs">
                    <LectureStateIcon state={lecture.state} />
                    <span className="min-w-0 flex-1 truncate">
                      {lecture.number}. {lecture.title}
                    </span>
                    {lecture.seconds !== undefined && (
                      <span className="shrink-0 text-muted tabular-nums">
                        {formatRoughDuration(lecture.seconds)}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </li>
        )
      })}
    </ul>
  )
}

interface LectureStateIconProps {
  readonly state: string
}

function LectureStateIcon({ state }: LectureStateIconProps): ReactElement {
  switch (state) {
    case LECTURE_STATE.done:
      return <Check className="size-3.5 shrink-0 text-success" aria-label="Downloaded" />
    case LECTURE_STATE.skipped:
      return <Check className="size-3.5 shrink-0 text-muted" aria-label="Already downloaded" />
    case LECTURE_STATE.active:
      return (
        <LoaderCircle
          className="size-3.5 shrink-0 animate-spin text-accent"
          aria-label="Downloading"
        />
      )
    case LECTURE_STATE.failed:
      return <CircleAlert className="size-3.5 shrink-0 text-danger" aria-label="Failed" />
    default:
      return <Minus className="size-3.5 shrink-0 text-muted" aria-label="Waiting" />
  }
}
