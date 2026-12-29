import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { Check, Download, ListTree, Pencil, Play, Square, Trash2, X } from 'lucide-react'
import { changeSavedCourseUrl, deleteSavedCourse } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { SavedCourse } from '../../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { TEXT_FIELD } from '../../../ui/text-field'
import type { CourseJob } from './course-job'
import { CourseJobBadge } from './CourseJobBadge'
import { CourseProgress } from './CourseProgress'
import { useCourseJobActions } from './use-course-job-actions'

interface SavedCourseRowProps {
  readonly course: SavedCourse
  readonly courseJob: CourseJob | undefined
  readonly loginNote: string
  readonly onDownload: () => void
  readonly onShowDetails: (jobId: string) => void
}

export function SavedCourseRow({
  course,
  courseJob,
  loginNote,
  onDownload,
  onShowDetails,
}: SavedCourseRowProps): ReactElement {
  const queryClient = useQueryClient()
  const [draftUrl, setDraftUrl] = useState<string | undefined>(undefined)
  const [isConfirmingDelete, setIsConfirmingDelete] = useState(false)
  const refresh = (): Promise<void> =>
    queryClient.invalidateQueries({ queryKey: QUERY_KEYS.savedCourses })
  const change = useMutation({
    mutationFn: (courseUrl: string) => changeSavedCourseUrl(course.id, courseUrl),
    onSuccess: async () => {
      setDraftUrl(undefined)
      await refresh()
    },
  })
  const remove = useMutation({ mutationFn: () => deleteSavedCourse(course.id), onSuccess: refresh })
  const job = courseJob?.current
  const { activeJob, stoppedJob, isStopping, isResuming, ...jobActions } = useCourseJobActions(
    course.courseUrl,
    job,
  )
  const error = change.error ?? remove.error ?? jobActions.error

  return (
    <li className="grid gap-2 rounded-xl border border-line bg-page px-4 py-3">
      {draftUrl === undefined ? (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="grid min-w-0 gap-0.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-semibold wrap-anywhere">
                {course.title ?? course.courseUrl}
              </span>
              {job !== undefined && <CourseJobBadge job={job} isStopping={isStopping} />}
            </div>
            {course.title !== undefined && (
              <span className="text-xs wrap-anywhere text-muted">{course.courseUrl}</span>
            )}
            <span className="text-xs text-muted">{loginNote}</span>
          </div>
          {isConfirmingDelete ? (
            <div className="flex max-w-full shrink-0 flex-wrap items-center gap-1.5">
              <span className="text-xs text-muted">Remove from the list? Files stay.</span>
              <Button
                variant={ButtonVariant.Danger}
                size={ButtonSize.Small}
                icon={Trash2}
                isLoading={remove.isPending}
                disabled={remove.isPending}
                onClick={() => {
                  remove.mutate()
                }}
              >
                Remove
              </Button>
              <Button
                variant={ButtonVariant.Ghost}
                size={ButtonSize.Small}
                onClick={() => {
                  setIsConfirmingDelete(false)
                }}
              >
                Keep
              </Button>
            </div>
          ) : (
            <div className="flex max-w-full shrink-0 flex-wrap items-center gap-1.5">
              {stoppedJob !== undefined && (
                <Button
                  variant={ButtonVariant.Primary}
                  size={ButtonSize.Small}
                  icon={Play}
                  isLoading={isResuming}
                  disabled={isResuming}
                  onClick={() => {
                    jobActions.resume(stoppedJob)
                  }}
                >
                  Resume
                </Button>
              )}
              {activeJob === undefined ? (
                <Button
                  variant={
                    stoppedJob === undefined ? ButtonVariant.Primary : ButtonVariant.Secondary
                  }
                  size={ButtonSize.Small}
                  icon={Download}
                  disabled={isResuming}
                  onClick={onDownload}
                >
                  Download
                </Button>
              ) : (
                <Button
                  variant={ButtonVariant.Secondary}
                  size={ButtonSize.Small}
                  icon={Square}
                  isLoading={isStopping}
                  disabled={isStopping}
                  onClick={() => {
                    jobActions.cancel(activeJob.id)
                  }}
                >
                  Cancel
                </Button>
              )}
              {job !== undefined && job.progress.totalLectures > 0 && (
                <Button
                  variant={ButtonVariant.Ghost}
                  size={ButtonSize.Small}
                  icon={ListTree}
                  onClick={() => {
                    onShowDetails(job.id)
                  }}
                >
                  Details
                </Button>
              )}
              <Button
                variant={ButtonVariant.Ghost}
                size={ButtonSize.Small}
                icon={Pencil}
                onClick={() => {
                  setDraftUrl(course.courseUrl)
                }}
              >
                Edit
              </Button>
              <Button
                variant={ButtonVariant.Danger}
                size={ButtonSize.Small}
                icon={Trash2}
                onClick={() => {
                  setIsConfirmingDelete(true)
                }}
              >
                Delete
              </Button>
            </div>
          )}
        </div>
      ) : (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            change.mutate(draftUrl)
          }}
        >
          <input
            className={`${TEXT_FIELD} min-w-64 flex-1`}
            type="url"
            required
            aria-label="Course link"
            value={draftUrl}
            onChange={(event) => {
              setDraftUrl(event.target.value)
            }}
          />
          <Button
            type="submit"
            variant={ButtonVariant.Primary}
            size={ButtonSize.Small}
            icon={Check}
            isLoading={change.isPending}
            disabled={change.isPending}
          >
            Save
          </Button>
          <Button
            variant={ButtonVariant.Ghost}
            size={ButtonSize.Small}
            icon={X}
            onClick={() => {
              setDraftUrl(undefined)
            }}
          >
            Cancel
          </Button>
        </form>
      )}
      {courseJob !== undefined && draftUrl === undefined && (
        <CourseProgress courseJob={courseJob} />
      )}
      {error !== null && (
        <p className="text-[13px] text-danger" role="alert">
          {error.message}
        </p>
      )}
    </li>
  )
}
