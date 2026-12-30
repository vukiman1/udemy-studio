import type { ReactElement } from 'react'
import { useJobs } from '../../../api/download-queries'
import { DialogName, useOpenDialog } from '../../../app/open-dialog'
import { jobsOfCourse } from '../saved-courses/course-job'
import { JobDetailDialog } from './JobDetailDialog'

// OpenJobDetail shows the download opened from a course, along with the other downloads of that course.
export function OpenJobDetail(): ReactElement | null {
  const jobs = useJobs()
  const dialog = useOpenDialog()
  if (dialog.name !== DialogName.Job) return null
  const job = jobs.data?.find(({ id }) => id === dialog.id)
  return job === undefined ? null : (
    <JobDetailDialog
      key={job.id}
      job={job}
      attempts={jobsOfCourse(jobs.data ?? [], job.courseUrl)}
      onShowAttempt={(jobId) => {
        dialog.open(DialogName.Job, jobId)
      }}
      onClose={dialog.close}
    />
  )
}
