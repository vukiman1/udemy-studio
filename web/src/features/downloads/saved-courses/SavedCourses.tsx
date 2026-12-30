import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { Plus } from 'lucide-react'
import {
  addSavedCourse,
  useJobs,
  useLoginStatus,
  usePastedLogins,
  useSavedCourses,
} from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import { DialogName, useOpenDialog } from '../../../app/open-dialog'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { TEXT_FIELD } from '../../../ui/text-field'
import { loginProblem } from '../login-source'
import { isActive } from '../job-list'
import { lastFinishedJob, resolveCourseJob, type CourseJob } from './course-job'
import { CoursePreviewDialog } from './CoursePreviewDialog'
import { SavedCourseRow } from './SavedCourseRow'

export function SavedCourses(): ReactElement {
  const queryClient = useQueryClient()
  const saved = useSavedCourses()
  const jobs = useJobs()
  const pastedLogins = usePastedLogins()
  const loginStatus = useLoginStatus()
  const [courseUrl, setCourseUrl] = useState('')
  const dialog = useOpenDialog()
  const previewed =
    dialog.name === DialogName.Download
      ? saved.data?.find((course) => String(course.id) === dialog.id)
      : undefined
  const add = useMutation({
    mutationFn: () => addSavedCourse(courseUrl.trim()),
    onSuccess: async () => {
      setCourseUrl('')
      await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.savedCourses })
    },
  })

  const rows = (saved.data ?? [])
    .map((course) => ({
      course,
      courseJob:
        resolveCourseJob(jobs.data ?? [], course.courseUrl) ??
        lastFinishedJob(jobs.data ?? [], course.courseUrl),
    }))
    // The sort is stable: what is downloading comes first, the rest keeps its order.
    .sort((left, right) => activeFirst(right.courseJob) - activeFirst(left.courseJob))

  return (
    <section className="grid gap-4 rounded-[20px] bg-card p-6" aria-labelledby="courses-title">
      <h2 id="courses-title" className="text-base font-semibold">
        Courses
      </h2>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          add.mutate()
        }}
      >
        <input
          className={`${TEXT_FIELD} min-w-64 flex-1`}
          type="url"
          required
          aria-label="Course link"
          placeholder="https://<portal>.udemy.com/course/<course-slug>/"
          value={courseUrl}
          onChange={(event) => {
            setCourseUrl(event.target.value)
          }}
        />
        <Button
          type="submit"
          variant={ButtonVariant.Secondary}
          size={ButtonSize.Large}
          icon={Plus}
          isLoading={add.isPending}
          disabled={add.isPending}
        >
          Add
        </Button>
      </form>
      {add.isError && (
        <p className="text-[13px] text-danger" role="alert">
          {add.error.message}
        </p>
      )}
      {saved.isError && (
        <p className="text-[13px] text-danger" role="alert">
          {saved.error.message}
        </p>
      )}
      {jobs.isError && (
        <p className="text-[13px] text-danger" role="alert">
          Could not load the downloads ({jobs.error.message}).
        </p>
      )}
      {saved.data?.length === 0 && <p className="text-sm text-muted">No saved courses yet.</p>}
      {saved.data !== undefined && saved.data.length > 0 && (
        <ul className="-mb-2 grid list-none divide-y divide-line">
          {rows.map(({ course, courseJob }) => (
            <SavedCourseRow
              key={course.id}
              course={course}
              courseJob={courseJob}
              loginProblem={loginProblem(course.courseUrl, pastedLogins.data, loginStatus.data)}
              onDownload={() => {
                dialog.open(DialogName.Download, String(course.id))
              }}
              onShowDetails={(jobId) => {
                dialog.open(DialogName.Job, jobId)
              }}
            />
          ))}
        </ul>
      )}
      {previewed !== undefined && <CoursePreviewDialog course={previewed} onClose={dialog.close} />}
    </section>
  )
}

function activeFirst(courseJob: CourseJob | undefined): number {
  return courseJob !== undefined && isActive(courseJob.current) ? 1 : 0
}
