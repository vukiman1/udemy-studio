import type { ReactElement } from 'react'
import { Download } from 'lucide-react'
import { DOWNLOADS_UNAVAILABLE_STATUS, useJobs } from '../../api/download-queries'
import { ApiRequestError } from '../../api/queries'
import { EmptyState } from '../../ui/EmptyState'
import { OpenJobDetail } from './job-detail/OpenJobDetail'
import { SavedCourses } from './saved-courses/SavedCourses'
import { UdemyAccount } from './UdemyAccount'
import { useJobEvents } from './use-job-events'

export function DownloadsPage(): ReactElement {
  const jobs = useJobs()
  const isUnavailable =
    jobs.error instanceof ApiRequestError && jobs.error.status === DOWNLOADS_UNAVAILABLE_STATUS
  useJobEvents(jobs.data !== undefined)

  return (
    <main className="grid max-w-[1056px] content-start gap-5 px-5 py-8 md:px-10 md:py-10">
      <h1 className="text-[30px] font-semibold">Downloads</h1>
      {isUnavailable ? (
        <EmptyState
          icon={Download}
          title="Downloads unavailable on this machine"
          body="The server needs yt-dlp and aria2c. Install them or pass --yt-dlp and --aria2c."
        />
      ) : (
        <>
          <SavedCourses />
          <UdemyAccount />
          <OpenJobDetail />
        </>
      )}
    </main>
  )
}
