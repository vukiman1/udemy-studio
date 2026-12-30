import type { ReactElement } from 'react'
import { useJobs } from '../../../api/download-queries'
import { DialogName, useOpenDialog } from '../../../app/open-dialog'
import { JobDetailDialog } from './JobDetailDialog'

// OpenJobDetail shows the job opened from either the saved courses or the history.
export function OpenJobDetail(): ReactElement | null {
  const jobs = useJobs()
  const dialog = useOpenDialog()
  if (dialog.name !== DialogName.Job) return null
  const job = jobs.data?.find(({ id }) => id === dialog.id)
  return job === undefined ? null : (
    <JobDetailDialog key={job.id} job={job} onClose={dialog.close} />
  )
}
