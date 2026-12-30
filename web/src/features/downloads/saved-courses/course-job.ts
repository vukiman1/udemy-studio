import type { Job } from '../../../api/types'
import { isActive } from '../job-list'
import { coversChapters } from './chapter-filter'
import { isSameCourse } from './course-url'

export interface CourseJob {
  readonly current: Job
  readonly measured: Job
  readonly latestAttempt: Job
}

export function isStopped(job: Job): boolean {
  return job.status === 'failed' || job.status === 'cancelled'
}

export function jobsOfCourse(jobs: readonly Job[], courseUrl: string): readonly Job[] {
  return jobs
    .filter((job) => isSameCourse(job.courseUrl, courseUrl))
    .sort((left, right) => right.createdAt.localeCompare(left.createdAt))
}

// lastFinishedJob is what a course shows when nothing about it needs attention.
export function lastFinishedJob(jobs: readonly Job[], courseUrl: string): CourseJob | undefined {
  const finished = jobsOfCourse(jobs, courseUrl).filter((job) => job.status === 'succeeded')
  const latest = finished.find((job) => job.chapters === undefined) ?? finished[0]
  return latest === undefined ? undefined : singleJob(latest)
}

export function resolveCourseJob(jobs: readonly Job[], courseUrl: string): CourseJob | undefined {
  const newestFirst = jobsOfCourse(jobs, courseUrl)

  const active =
    newestFirst.find((job) => job.status === 'running') ?? newestFirst.findLast(isActive)
  if (active !== undefined) return singleJob(active)

  const relevant = newestFirst.filter(
    (job, position) =>
      !newestFirst.slice(0, position).some((newer) => coversChapters(newer.chapters, job.chapters)),
  )
  const stopped = relevant.filter(isStopped)
  const latestStopped = stopped[0]
  if (latestStopped !== undefined) {
    const current = stopped.find((job) => job.chapters === undefined) ?? latestStopped
    return {
      current,
      measured: lastMeasuredAttempt(current, newestFirst),
      latestAttempt: latestStopped,
    }
  }

  const withErrors = relevant.find((job) => job.failures.length > 0)
  return withErrors === undefined ? undefined : singleJob(withErrors)
}

function singleJob(job: Job): CourseJob {
  return { current: job, measured: job, latestAttempt: job }
}

function lastMeasuredAttempt(stopped: Job, newestFirst: readonly Job[]): Job {
  const attempts = newestFirst
    .slice(newestFirst.indexOf(stopped))
    .filter((job) => job.chapters === stopped.chapters)
  const lastSuccess = attempts.findIndex((job) => job.status === 'succeeded')
  const sinceSuccess = lastSuccess === -1 ? attempts : attempts.slice(0, lastSuccess)
  return sinceSuccess.find((job) => job.progress.totalLectures > 0) ?? stopped
}
