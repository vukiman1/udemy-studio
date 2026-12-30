import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { CourseSummary } from '../../api/types'
import { LibraryPage } from './LibraryPage'

const COURSE: CourseSummary = {
  id: 'c1',
  title: 'Backend Fundamentals',
  playableLectures: 4,
  completedLectures: 1,
  sizeBytes: 15_800_000_000,
}

function respondWith(routes: Record<string, () => Response>): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname
    const route = routes[path]
    return Promise.resolve(route === undefined ? new Response(null, { status: 404 }) : route())
  })
}

function Address(): ReactElement {
  return <output data-testid="address">{useLocation().search}</output>
}

function renderPage(address = '/'): void {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const tree: ReactElement = (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <LibraryPage />
        <Address />
      </MemoryRouter>
    </QueryClientProvider>
  )
  render(tree)
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('LibraryPage', () => {
  it('lists courses with their completion and size', async () => {
    respondWith({ '/api/courses': () => Response.json([COURSE]) })
    renderPage()
    expect(await screen.findByText('Backend Fundamentals')).toBeInTheDocument()
    expect(screen.getByText('1 / 4')).toBeInTheDocument()
    expect(screen.getByText('Local 15.8 GB')).toBeInTheDocument()
  })

  it('continues each course where the learner left it', async () => {
    const resumed: CourseSummary = {
      ...COURSE,
      id: 'c2',
      title: 'Resumed',
      resume: { courseId: 'c2', lectureId: 'l7', positionSeconds: 12 },
    }
    respondWith({ '/api/courses': () => Response.json([COURSE, resumed]) })
    renderPage()
    const links = await screen.findAllByRole('link', { name: 'Continue' })
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      '/courses/c1',
      '/courses/c2/lectures/l7',
    ])
  })

  it('explains when the server cannot list the library, and loads it again on retry', async () => {
    let isServerBack = false
    respondWith({
      '/api/courses': () =>
        isServerBack ? Response.json([COURSE]) : new Response(null, { status: 500 }),
    })
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load the library')
    isServerBack = true
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }))
    expect(await screen.findByText('Backend Fundamentals')).toBeInTheDocument()
  })

  it('points to the downloads page when the library is empty', async () => {
    respondWith({ '/api/courses': () => Response.json([]) })
    renderPage()
    expect(await screen.findByText('No courses yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Download a course' })).toHaveAttribute(
      'href',
      '/downloads',
    )
  })
})

describe('LibraryPage with a dialog in the address', () => {
  const machine = {
    id: 'm1',
    name: 'Mac mini',
    hasToken: true,
    isOnline: true,
    lastSeenAt: '2026-12-30T04:00:00Z',
    mergesAutomatically: false,
    finished: 0,
    bytesBefore: 0,
    bytesAfter: 0,
    videos: [],
  }
  const run = {
    state: 'running',
    finished: 1,
    total: 5,
    staged: 0,
    bytesBefore: 0,
    bytesAfter: 0,
    skipped: [],
    failed: [],
  }

  function respondWithCompression(): void {
    HTMLDialogElement.prototype.showModal = function showModal(): void {
      this.open = true
    }
    respondWith({
      '/healthz': () => Response.json({ role: 'library' }),
      '/api/courses': () => Response.json([COURSE]),
      '/api/library/tools': () =>
        Response.json([
          { courseId: 'c1', translation: { missingLectures: 0 }, compression: { run } },
        ]),
      '/api/compression/machines': () =>
        Response.json({ hasSharedToken: false, machines: [machine] }),
      '/api/compression/staged': () => Response.json({ videos: [] }),
    })
  }

  it('opens the same machine again after a reload', async () => {
    respondWithCompression()
    renderPage('/?dialog=compress&id=c1&view=Mac+mini')
    expect(await screen.findByRole('heading', { name: 'Mac mini' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'All machines' }))
    expect(screen.getByTestId('address')).toHaveTextContent('?dialog=compress&id=c1')
    expect(screen.getByRole('heading', { name: 'Compressing videos' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByTestId('address')).toBeEmptyDOMElement()
  })

  it('opens nothing for a course that is not there', async () => {
    respondWithCompression()
    renderPage('/?dialog=compress&id=gone')
    expect(await screen.findByText('Backend Fundamentals')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})

describe('LibraryPage after a failed background refresh', () => {
  it('keeps showing the courses it already has', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    let failNext = false
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const path = new URL(input instanceof Request ? input.url : String(input)).pathname
      if (path === '/api/library/tools') return Promise.resolve(Response.json([]))
      return Promise.resolve(
        failNext ? new Response(null, { status: 503 }) : Response.json([COURSE]),
      )
    })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <LibraryPage />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Backend Fundamentals')).toBeInTheDocument()
    failNext = true
    await client.refetchQueries({ queryKey: ['courses'] })
    expect(await screen.findByText(/Could not refresh/)).toBeInTheDocument()
    expect(screen.getByText('Backend Fundamentals')).toBeInTheDocument()
  })
})
