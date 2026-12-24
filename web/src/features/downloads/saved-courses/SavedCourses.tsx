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
import type { SavedCourse } from '../../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { TEXT_FIELD } from '../../../ui/text-field'
import { JobDetailDialog } from '../job-detail/JobDetailDialog'
import { courseHost, describeLoginSource, resolveLoginSource } from '../login-source'
import { resolveCourseJob } from './course-job'
import { CoursePreviewDialog } from './CoursePreviewDialog'
import { SavedCourseRow } from './SavedCourseRow'

export function SavedCourses(): ReactElement {
  const queryClient = useQueryClient()
  const saved = useSavedCourses()
  const jobs = useJobs()
  const pastedLogins = usePastedLogins()
  const loginStatus = useLoginStatus()
  const [courseUrl, setCourseUrl] = useState('')
  const [previewed, setPreviewed] = useState<SavedCourse | undefined>(undefined)
  const [detailJobId, setDetailJobId] = useState<string | undefined>(undefined)
  const detailJob = jobs.data?.find((job) => job.id === detailJobId)
  const add = useMutation({
    mutationFn: () => addSavedCourse(courseUrl.trim()),
    onSuccess: async () => {
      setCourseUrl('')
      await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.savedCourses })
    },
  })

  const loginNoteOf = (course: SavedCourse): string => {
    const host = courseHost(course.courseUrl)
    if (host === undefined) return ''
    return describeLoginSource(
      host,
      resolveLoginSource(host, pastedLogins.data ?? [], loginStatus.data),
    )
  }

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
          Add course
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
      {saved.data?.length === 0 && <p className="text-sm text-muted">No saved courses yet.</p>}
      {saved.data !== undefined && saved.data.length > 0 && (
        <ul className="grid list-none gap-2">
          {saved.data.map((course) => (
            <SavedCourseRow
              key={course.id}
              course={course}
              courseJob={resolveCourseJob(jobs.data ?? [], course.courseUrl)}
              loginNote={loginNoteOf(course)}
              onDownload={() => {
                setPreviewed(course)
              }}
              onShowDetails={setDetailJobId}
            />
          ))}
        </ul>
      )}
      {detailJob !== undefined && (
        <JobDetailDialog
          job={detailJob}
          onClose={() => {
            setDetailJobId(undefined)
          }}
        />
      )}
      {previewed !== undefined && (
        <CoursePreviewDialog
          course={previewed}
          onClose={() => {
            setPreviewed(undefined)
          }}
        />
      )}
    </section>
  )
}
