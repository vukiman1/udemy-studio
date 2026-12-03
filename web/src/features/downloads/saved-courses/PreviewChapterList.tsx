import { useState, type ReactElement } from 'react'
import { Check, ChevronRight } from 'lucide-react'
import type { ChapterPreview, LecturePreview } from '../../../api/types'
import { formatRoughDuration } from '../../../app/rough-duration'
import { toggled } from '../../../ui/toggled'
import { isNewLecture, isNewVideo, totalsOf } from './preview-totals'

interface PreviewChapterListProps {
  readonly chapters: readonly ChapterPreview[]
  readonly selected: ReadonlySet<number>
  readonly onChange: (selected: ReadonlySet<number>) => void
}

export function PreviewChapterList({
  chapters,
  selected,
  onChange,
}: PreviewChapterListProps): ReactElement {
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(new Set())

  return (
    <ul className="m-0 grid max-h-80 [scrollbar-width:thin] list-none gap-1 overflow-y-auto rounded-xl bg-page p-1.5">
      {chapters.map((chapter) => {
        const { newLectureCount, newSeconds } = totalsOf([chapter])
        const isOpen = expanded.has(chapter.index)
        return (
          <li key={chapter.index}>
            <div className="flex items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-ink/5">
              <button
                type="button"
                aria-expanded={isOpen}
                aria-label={`${isOpen ? 'Collapse' : 'Expand'} ${chapter.dir}`}
                className="grid size-6 shrink-0 place-items-center bg-transparent p-0 text-muted"
                onClick={() => {
                  setExpanded(toggled(expanded, chapter.index))
                }}
              >
                <ChevronRight
                  className={`size-4 transition-transform ${isOpen ? 'rotate-90' : ''}`}
                  aria-hidden="true"
                />
              </button>
              <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-[13px]">
                <input
                  type="checkbox"
                  className="size-4 shrink-0 accent-accent"
                  checked={selected.has(chapter.index)}
                  onChange={() => {
                    onChange(toggled(selected, chapter.index))
                  }}
                />
                <span className="min-w-0 flex-1 truncate" title={chapter.dir}>
                  {chapter.dir}
                </span>
                <span className="shrink-0 text-xs text-muted tabular-nums">
                  {newLectureCount === 0
                    ? 'Complete'
                    : newSeconds === 0
                      ? `${String(newLectureCount)} to update`
                      : `${String(newLectureCount)} new · ${formatRoughDuration(newSeconds)}`}
                </span>
              </label>
            </div>
            {isOpen && (
              <ul className="m-0 grid list-none gap-0.5 py-1 pr-2 pl-12">
                {chapter.lectures.map((lecture) => (
                  <li key={lecture.number} className="flex items-center gap-2 text-xs text-muted">
                    <span
                      className="min-w-0 flex-1 truncate"
                      title={`${String(lecture.number)}. ${lecture.title}`}
                    >
                      {lecture.number}. {lecture.title}
                    </span>
                    {lecture.durationSeconds !== undefined && (
                      <span className="shrink-0 tabular-nums">
                        {formatRoughDuration(lecture.durationSeconds)}
                      </span>
                    )}
                    <LectureState lecture={lecture} />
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

interface LectureStateProps {
  readonly lecture: LecturePreview
}

function LectureState({ lecture }: LectureStateProps): ReactElement {
  if (!lecture.isDownloadable) return <span className="w-14 shrink-0 text-right">Skipped</span>
  if (isNewVideo(lecture)) return <span className="w-14 shrink-0 text-right text-ink">New</span>
  if (isNewLecture(lecture))
    return <span className="w-14 shrink-0 text-right text-ink">Update</span>
  return (
    <span className="flex w-14 shrink-0 justify-end text-success">
      <Check className="size-3.5" aria-label="Already downloaded" />
    </span>
  )
}
