import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { Download, LoaderCircle } from 'lucide-react'
import { createJob, useCoursePreview } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { ChapterPreview, Job, SavedCourse } from '../../../api/types'
import { Dialog, DialogBody, DialogFooter, DialogWidth } from '../../../app/Dialog'
import { formatRoughDuration } from '../../../app/rough-duration'
import { Button, ButtonVariant } from '../../../ui/Button'
import { upsertJob } from '../job-list'
import { formatChapterFilter } from './chapter-filter'
import { PreviewChapterList } from './PreviewChapterList'
import { totalsOf } from './preview-totals'

interface CoursePreviewDialogProps {
  readonly course: SavedCourse
  readonly onClose: () => void
}

export function CoursePreviewDialog({ course, onClose }: CoursePreviewDialogProps): ReactElement {
  const preview = useCoursePreview(course.id)
  return (
    <Dialog
      label={`Download ${course.title ?? course.courseUrl}`}
      width={DialogWidth.Wide}
      onClose={onClose}
    >
      {preview.data === undefined ? (
        <PreviewPending
          error={preview.error}
          onRetry={() => {
            void preview.refetch()
          }}
          onClose={onClose}
        />
      ) : (
        <PreviewChoice course={course} chapters={preview.data.chapters} onClose={onClose} />
      )}
    </Dialog>
  )
}

interface PreviewPendingProps {
  readonly error: Error | null
  readonly onRetry: () => void
  readonly onClose: () => void
}

function PreviewPending({ error, onRetry, onClose }: PreviewPendingProps): ReactElement {
  return (
    <>
      <DialogBody>
        {error === null ? (
          <p className="flex items-center gap-2 text-muted">
            <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
            Fetching the course contents…
          </p>
        ) : (
          <p className="text-[13px] text-danger" role="alert">
            {error.message}
          </p>
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant={ButtonVariant.Ghost} onClick={onClose}>
          Cancel
        </Button>
        {error !== null && <Button onClick={onRetry}>Try again</Button>}
      </DialogFooter>
    </>
  )
}

interface PreviewChoiceProps {
  readonly course: SavedCourse
  readonly chapters: readonly ChapterPreview[]
  readonly onClose: () => void
}

function PreviewChoice({ course, chapters, onClose }: PreviewChoiceProps): ReactElement {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<ReadonlySet<number>>(
    new Set(chapters.map((chapter) => chapter.index)),
  )
  const chosen = chapters.filter((chapter) => selected.has(chapter.index))
  const { lectureCount, newLectureCount, newSeconds } = totalsOf(chosen)
  const confirm = useMutation({
    mutationFn: () => {
      const filter = formatChapterFilter(selected, chapters.length)
      return createJob({
        courseUrl: course.courseUrl,
        ...(filter === undefined ? {} : { chapters: filter }),
      })
    },
    onSuccess: (job) => {
      queryClient.setQueryData<Job[]>(QUERY_KEYS.jobs, (current) => upsertJob(current ?? [], job))
      onClose()
    },
  })

  return (
    <>
      <DialogBody>
        <p className="text-[13px] text-muted">
          {chapters.length} chapters · {lectureCount} lectures ·{' '}
          {newLectureCount === 0
            ? 'nothing new to download, confirming only refreshes the course info'
            : `${String(newLectureCount)} new, ${formatRoughDuration(newSeconds)}`}
        </p>
        <PreviewChapterList chapters={chapters} selected={selected} onChange={setSelected} />
        {confirm.isError && (
          <p className="text-[13px] text-danger" role="alert">
            {confirm.error.message}
          </p>
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant={ButtonVariant.Ghost} onClick={onClose}>
          Cancel
        </Button>
        <Button
          variant={ButtonVariant.Primary}
          icon={Download}
          isLoading={confirm.isPending}
          disabled={selected.size === 0 || confirm.isPending}
          onClick={() => {
            confirm.mutate()
          }}
        >
          {newLectureCount === 0 ? 'Refresh course info' : 'Confirm download'}
        </Button>
      </DialogFooter>
    </>
  )
}
