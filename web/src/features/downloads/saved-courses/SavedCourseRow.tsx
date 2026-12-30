import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { Check, Download, Pencil, Play, Square, Trash2, X } from 'lucide-react'
import { changeSavedCourseUrl, deleteSavedCourse } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { SavedCourse } from '../../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { MoreMenu } from '../../../ui/MoreMenu'
import { TEXT_FIELD } from '../../../ui/text-field'
import type { CourseJob } from './course-job'
import { CourseJobBadge } from './CourseJobBadge'
import { CourseProgress } from './CourseProgress'
import { useCourseJobActions } from './use-course-job-actions'

interface SavedCourseRowProps {
  readonly course: SavedCourse
  readonly courseJob: CourseJob | undefined
  readonly loginProblem: string | undefined
  readonly onDownload: () => void
  readonly onShowDetails: (jobId: string) => void
}

export function SavedCourseRow({
  course,
  courseJob,
  loginProblem,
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
  const isFinished = job?.status === 'succeeded'
  const hasMenuOnly = isFinished && !isConfirmingDelete
  const name = course.title ?? course.courseUrl
  // An attempt that stopped before the lectures were known has nothing to show; the one measured does.
  const detailJob = [job, courseJob?.measured].find(
    (candidate) => candidate !== undefined && candidate.progress.totalLectures > 0,
  )
  const error = change.error ?? remove.error ?? jobActions.error

  return (
    <li className="grid gap-2 py-3.5">
      {draftUrl === undefined ? (
        <div
          className={`flex items-center justify-between gap-3 ${hasMenuOnly ? '' : 'max-sm:flex-wrap'}`}
        >
          <div className={`grid min-w-0 flex-1 gap-2 ${hasMenuOnly ? '' : 'max-sm:basis-full'}`}>
            <div className="flex flex-wrap items-center gap-2">
              {detailJob === undefined ? (
                <span className="text-[15px] font-semibold wrap-anywhere">{name}</span>
              ) : (
                <button
                  type="button"
                  className="bg-transparent p-0 text-left text-[15px] font-semibold wrap-anywhere hover:text-accent-soft"
                  onClick={() => {
                    onShowDetails(detailJob.id)
                  }}
                >
                  {name}
                </button>
              )}
              {job !== undefined && <CourseJobBadge job={job} isStopping={isStopping} />}
            </div>
            <CourseProgress courseJob={courseJob} />
            {loginProblem !== undefined && !isFinished && (
              <p className="text-xs text-danger">{loginProblem}</p>
            )}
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
            <div className="flex shrink-0 items-center gap-1 max-sm:ml-auto">
              {activeJob !== undefined ? (
                <Button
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
              ) : stoppedJob !== undefined ? (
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
              ) : (
                !isFinished && (
                  <Button
                    variant={ButtonVariant.Primary}
                    size={ButtonSize.Small}
                    icon={Download}
                    onClick={onDownload}
                  >
                    Download
                  </Button>
                )
              )}
              {activeJob === undefined && (
                <MoreMenu
                  label={`More for ${name}`}
                  items={[
                    ...(job === undefined
                      ? []
                      : [
                          {
                            label: isFinished ? 'Download again' : 'Choose chapters',
                            icon: Download,
                            onChoose: onDownload,
                          },
                        ]),
                    {
                      label: 'Edit link',
                      icon: Pencil,
                      onChoose: () => {
                        setDraftUrl(course.courseUrl)
                      },
                    },
                    {
                      label: 'Delete',
                      icon: Trash2,
                      isDanger: true,
                      onChoose: () => {
                        setIsConfirmingDelete(true)
                      },
                    },
                  ]}
                />
              )}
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
      {error !== null && (
        <p className="text-[13px] text-danger" role="alert">
          {error.message}
        </p>
      )}
    </li>
  )
}
