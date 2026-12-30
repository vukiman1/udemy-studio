import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QUERY_KEYS } from '../../../api/queries'
import type { Job } from '../../../api/types'
import { upsertJob } from '../job-list'
import { OpenJobDetail } from '../job-detail/OpenJobDetail'
import { SavedCourses } from './SavedCourses'

const COURSE_URL = 'https://acme.udemy.com/course/spring/'
const CREATED_AT = '2026-12-23T08:00:00Z'

const STOPPED: Job = {
  id: 'stopped',
  courseUrl: COURSE_URL,
  status: 'failed',
  createdAt: CREATED_AT,
  error: 'boom',
  errorKind: 'other',
  failures: ['Intro'],
  progress: {
    courseTitle: 'Spring',
    totalLectures: 1,
    finishedCount: 1,
    pendingSeconds: 0,
    doneSeconds: 0,
  },
}
const QUEUED: Job = { ...STOPPED, id: 'new', status: 'queued', createdAt: '2026-12-23T09:00:00Z' }
const DETAIL = {
  chapters: [
    {
      index: 5,
      dir: '05 MVC',
      lectures: [
        { id: 1, number: 1, title: 'Intro', state: 'failed', reason: 'timeout', isRetryable: true },
      ],
    },
  ],
}

function renderCourses(onJobPosted: () => Response, address = '/'): QueryClient {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const request = input as Request
    const { pathname } = new URL(request.url)
    if (request.method === 'POST') return Promise.resolve(onJobPosted())
    if (pathname === '/api/jobs') return Promise.resolve(Response.json([STOPPED]))
    if (pathname.endsWith('/detail')) return Promise.resolve(Response.json(DETAIL))
    if (pathname === '/api/downloads/status') return Promise.resolve(Response.json({ hosts: [] }))
    if (pathname === '/api/saved-courses')
      return Promise.resolve(
        Response.json([{ id: 1, courseUrl: COURSE_URL, title: 'Spring', createdAt: CREATED_AT }]),
      )
    return Promise.resolve(Response.json([]))
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <SavedCourses />
        <OpenJobDetail />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function showModal(): void {
    this.open = true
  }
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('SavedCourses', () => {
  it('keeps the details open when a chapter is retried from them', async () => {
    renderCourses(() => Response.json({ ...QUEUED, chapters: '5' }, { status: 202 }))
    fireEvent.click(await screen.findByRole('button', { name: 'Spring' }))
    const retry = await screen.findByRole('button', { name: 'Retry' })
    fireEvent.click(retry)
    await waitFor(() => {
      expect(screen.getAllByText('Queued')).toHaveLength(2)
    })
    expect(within(screen.getByRole('dialog')).getByText('Queued')).toBeInTheDocument()
  })

  it('lists the other downloads of the course in its details', async () => {
    const client = renderCourses(() => Response.json(QUEUED))
    await screen.findByRole('button', { name: 'Spring' })
    act(() => {
      client.setQueryData<Job[]>(QUERY_KEYS.jobs, [{ ...QUEUED, status: 'succeeded' }, STOPPED])
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Spring' }))
    fireEvent.click(await screen.findByText('Failed · 1/1 lectures · 1 failed'))
    expect(await screen.findByText('Done · 1/1 lectures · 1 failed')).toHaveRole('button')
  })

  it.each([
    ['job', 'stopped'],
    ['download', '1'],
  ])('opens the %s dialog again after a reload', async (name, id) => {
    renderCourses(() => Response.json(QUEUED), `/?dialog=${name}&id=${id}`)
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })

  it('keeps a resumed job failed when its failure arrives before the response', async () => {
    const client = renderCourses(() => {
      client.setQueryData<Job[]>(QUERY_KEYS.jobs, (current) =>
        upsertJob(current ?? [], { ...QUEUED, status: 'failed', error: 'login rejected' }),
      )
      return Response.json(QUEUED, { status: 202 })
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Resume' }))
    expect(await screen.findByText('login rejected')).toBeInTheDocument()
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)))
    expect(screen.queryByText('Queued')).not.toBeInTheDocument()
  })

  it('drops a cancel error once that job is over', async () => {
    const client = renderCourses(() => Response.json(QUEUED, { status: 202 }))
    await screen.findByRole('button', { name: 'Resume' })
    vi.mocked(globalThis.fetch).mockResolvedValue(
      Response.json({ detail: 'job already finished' }, { status: 409 }),
    )
    act(() => {
      client.setQueryData<Job[]>(QUERY_KEYS.jobs, [{ ...STOPPED, status: 'running' }])
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('job already finished')
    act(() => {
      client.setQueryData<Job[]>(QUERY_KEYS.jobs, [STOPPED])
    })
    await screen.findByRole('button', { name: 'Resume' })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
