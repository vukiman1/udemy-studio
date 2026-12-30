import { describe, expect, it } from 'vitest'
import type { Job } from '../../../api/types'
import { lastFinishedJob, resolveCourseJob } from './course-job'

const COURSE_URL = 'https://acme.udemy.com/course/spring/'

function job(id: string, hour: number, overrides: Partial<Job> = {}, totalLectures = 120): Job {
  return {
    id,
    courseUrl: COURSE_URL,
    status: 'succeeded',
    createdAt: `2026-12-23T${String(hour).padStart(2, '0')}:00:00Z`,
    failures: [],
    progress: {
      courseTitle: 'Spring',
      totalLectures,
      finishedCount: 0,
      pendingSeconds: 0,
      doneSeconds: 0,
    },
    ...overrides,
  }
}

function currentId(jobs: readonly Job[]): string | undefined {
  return resolveCourseJob(jobs, COURSE_URL)?.current.id
}

describe('resolveCourseJob', () => {
  it('prefers the running job over a newer queued one', () => {
    const jobs = [job('queued', 2, { status: 'queued' }), job('running', 1, { status: 'running' })]
    expect(currentId(jobs)).toBe('running')
  })

  it('keeps a stopped course visible after one of its chapters is retried', () => {
    const jobs = [job('chapter', 2, { chapters: '5' }), job('course', 1, { status: 'cancelled' })]
    expect(currentId(jobs)).toBe('course')
  })

  it.each([
    { name: 'the whole course', chapters: undefined },
    { name: 'the same chapters', chapters: '5' },
  ])('forgets stopped chapters once $name finished later', ({ chapters }) => {
    const later = job('later', 2, chapters === undefined ? {} : { chapters })
    expect(currentId([later, job('stopped', 1, { status: 'failed', chapters: '5' })])).toBe(
      undefined,
    )
  })

  it('keeps the earlier progress when a resume stops before the course is planned', () => {
    const jobs = [
      job('resume', 2, { status: 'failed', errorKind: 'login' }, 0),
      job('first', 1, { status: 'cancelled' }),
    ]
    const resolved = resolveCourseJob(jobs, COURSE_URL)
    expect(resolved?.current.id).toBe('resume')
    expect(resolved?.measured.id).toBe('first')
  })

  it('shows a finished job only when it left errors', () => {
    expect(currentId([job('clean', 1)])).toBeUndefined()
    expect(currentId([job('errors', 1, { failures: ['Intro'] })])).toBe('errors')
  })

  it('does not borrow the progress of an earlier finished download', () => {
    const jobs = [job('retry', 2, { status: 'failed' }, 0), job('finished', 1)]
    expect(resolveCourseJob(jobs, COURSE_URL)?.measured.id).toBe('retry')
  })

  it('forgets a stopped chapter once a wider range finished later', () => {
    const jobs = [
      job('wider', 2, { chapters: '4-6' }),
      job('stopped', 1, { status: 'failed', chapters: '5' }),
    ]
    expect(currentId(jobs)).toBeUndefined()
  })

  it('keeps the errors of a finished course after one chapter is retried cleanly', () => {
    const jobs = [job('chapter', 2, { chapters: '5' }), job('course', 1, { failures: ['Intro'] })]
    expect(currentId(jobs)).toBe('course')
  })

  it('reports the newest failed attempt while resuming the whole course', () => {
    const jobs = [
      job('chapter', 2, { status: 'failed', chapters: '5' }),
      job('course', 1, { status: 'cancelled' }),
    ]
    const resolved = resolveCourseJob(jobs, COURSE_URL)
    expect(resolved?.current.id).toBe('course')
    expect(resolved?.latestAttempt.id).toBe('chapter')
  })

  it('ignores the jobs of other courses', () => {
    const other = job('other', 1, {
      status: 'running',
      courseUrl: 'https://acme.udemy.com/course/go/',
    })
    expect(currentId([other])).toBeUndefined()
  })
})

describe('lastFinishedJob', () => {
  it('prefers the whole course over a chapter fetched later', () => {
    const jobs = [job('chapter', 3, { chapters: '5' }), job('course', 2), job('older', 1)]
    expect(lastFinishedJob(jobs, COURSE_URL)?.current.id).toBe('course')
  })

  it('has nothing for a course that never finished', () => {
    expect(lastFinishedJob([job('stopped', 1, { status: 'failed' })], COURSE_URL)).toBeUndefined()
  })
})
