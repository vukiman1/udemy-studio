import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Job } from '../../../api/types'
import { SavedCourseRow } from './SavedCourseRow'

const COURSE_URL = 'https://acme.udemy.com/course/spring/'

function job(overrides: Partial<Job>): Job {
  return {
    id: 'job-1',
    courseUrl: COURSE_URL,
    status: 'running',
    createdAt: '2026-12-23T08:00:00Z',
    failures: [],
    progress: {
      courseTitle: 'Spring',
      totalLectures: 120,
      finishedCount: 46,
      pendingSeconds: 0,
      doneSeconds: 0,
    },
    ...overrides,
  }
}

function renderRow(current: Job, loginProblem?: string): void {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SavedCourseRow
        course={{ id: 1, courseUrl: COURSE_URL, title: 'Spring', createdAt: current.createdAt }}
        courseJob={{ current, measured: current, latestAttempt: current }}
        loginProblem={loginProblem}
        onDownload={vi.fn()}
        onShowDetails={vi.fn()}
      />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('SavedCourseRow', () => {
  it('shows how far a running download is and how many errors it met', () => {
    renderRow(job({ failures: ['Intro', 'Setup'] }))
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '38')
    expect(screen.getByText(/46 \/ 120 lectures/)).toHaveTextContent('2 failed')
  })

  it('says it is preparing until the lectures are known', () => {
    const { progress } = job({})
    renderRow(job({ progress: { ...progress, totalLectures: 0, finishedCount: 0 } }))
    expect(screen.getByText('Preparing…')).toBeInTheDocument()
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
  })

  it('shows Stopping after a cancel until the job ends', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(null, { status: 204 }))
    renderRow(job({}))
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(await screen.findByText('Stopping…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  })

  it('resumes a stopped download with the same chapters', async () => {
    const fetched = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(Response.json(job({ id: 'job-2', status: 'queued' }), { status: 202 }))
    renderRow(job({ status: 'failed', errorKind: 'interrupted', error: 'x', chapters: '1,3-5' }))
    expect(screen.getByText('Stopped')).toBeInTheDocument()
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '38')
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
    await waitFor(() => {
      expect(fetched).toHaveBeenCalledOnce()
    })
    const request = fetched.mock.calls[0]?.[0] as Request
    expect(await request.json()).toEqual({ courseUrl: COURSE_URL, chapters: '1,3-5' })
  })

  it('keeps one button for a finished course and the rest in the menu', () => {
    renderRow(job({ status: 'succeeded', failures: ['Intro'] }))
    expect(screen.getByText(/^120 lectures · 23 Dec 2026/)).toHaveTextContent('1 failed')
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Download/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'More for Spring' }))
    expect(screen.getByRole('button', { name: 'Download again' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Edit link' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(screen.getByText('Remove from the list? Files stay.')).toBeInTheDocument()
  })

  it('mentions a missing login only while there is something to download', () => {
    renderRow(job({ status: 'cancelled' }), 'No login for acme.udemy.com')
    expect(screen.getByText('No login for acme.udemy.com')).toBeInTheDocument()
    cleanup()
    renderRow(job({ status: 'succeeded' }), 'No login for acme.udemy.com')
    expect(screen.queryByText('No login for acme.udemy.com')).not.toBeInTheDocument()
  })
})
