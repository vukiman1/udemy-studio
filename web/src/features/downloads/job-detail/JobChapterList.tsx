import { useState, type ReactElement } from 'react'
import { ChevronRight } from 'lucide-react'
import type { JobDetail } from '../../../api/types'
import { toggled } from '../../../ui/toggled'
import { JobLectureRow } from './JobLectureRow'
import { FINISHED_STATES, LECTURE_STATE, isChapterOpen } from './lecture-state'

interface JobChapterListProps {
  readonly detail: JobDetail
  readonly courseUrl: string
  readonly retryQueued: ReadonlySet<number>
  readonly retryingChapter: number | undefined
  readonly onRetry: (chapterIndex: number) => void
}

export function JobChapterList({
  detail,
  courseUrl,
  retryQueued,
  retryingChapter,
  onRetry,
}: JobChapterListProps): ReactElement {
  const [opened, setOpened] = useState<ReadonlySet<number>>(new Set())
  return (
    <ul className="m-0 grid max-h-96 [scrollbar-width:thin] list-none gap-1 overflow-y-auto rounded-xl bg-page p-1.5">
      {detail.chapters.map((chapter) => {
        const doneCount = chapter.lectures.filter((lecture) =>
          FINISHED_STATES.includes(lecture.state),
        ).length
        const needsAttention = chapter.lectures.some(
          (lecture) =>
            lecture.state === LECTURE_STATE.active || lecture.state === LECTURE_STATE.failed,
        )
        const isOpen = isChapterOpen(needsAttention, opened.has(chapter.index))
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
              <span className="min-w-0 flex-1 truncate" title={chapter.dir}>
                {chapter.dir}
              </span>
              <span className="shrink-0 text-xs text-muted tabular-nums">
                {doneCount}/{chapter.lectures.length}
              </span>
            </button>
            {isOpen && (
              <ul className="m-0 grid list-none gap-1.5 py-1 pr-2 pl-9">
                {chapter.lectures.map((lecture) => (
                  <JobLectureRow
                    key={lecture.number}
                    lecture={lecture}
                    courseUrl={courseUrl}
                    isRetryQueued={retryQueued.has(chapter.index)}
                    isRetrying={retryingChapter === chapter.index}
                    onRetry={() => {
                      onRetry(chapter.index)
                    }}
                  />
                ))}
              </ul>
            )}
          </li>
        )
      })}
    </ul>
  )
}
