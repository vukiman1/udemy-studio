import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchivedCourse, ArchivePlan, CourseSummary } from '../../api/types'
import { LibraryPage } from './LibraryPage'

const ON_DRIVE: ArchivedCourse = {
  courseId: 'c1',
  title: 'Backend Fundamentals',
  sizeBytes: 1_100_000_000,
  archivedChapters: 8,
  totalChapters: 8,
  awayChapters: 8,
  changed: false,
  isHere: false,
}
const BACK_HERE: CourseSummary = {
  id: 'c1',
  title: 'Backend Fundamentals',
  playableLectures: 4,
  completedLectures: 0,
  sizeBytes: 140_000_000,
}
const PLAN: ArchivePlan = {
  chapters: [],
  sharedPendingBytes: 0,
  downloads: [
    { dir: '01 Intro', sizeBytes: 140_000_000, pendingBytes: 140_000_000, missingFiles: 0 },
  ],
  localFreeBytes: 1_000_000_000,
}

interface Server {
  courses: CourseSummary[]
  archived: ArchivedCourse[] | undefined
  account: string
}

function renderLibrary(server: Server): QueryClient {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname
    const routes: Record<string, unknown> = {
      '/healthz': { status: 'ok', role: 'library' },
      '/api/google': { state: server.account },
      '/api/courses': server.courses,
      '/api/library/tools': [],
      '/api/archive': server.archived,
      '/api/archive/runs': [],
      '/api/courses/c1/archive/plan': PLAN,
    }
    const body = routes[path]
    return Promise.resolve(
      body === undefined ? new Response(null, { status: 404 }) : Response.json(body),
    )
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <LibraryPage />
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

describe('OnDriveSection', () => {
  it('lists the courses that are only on Drive', async () => {
    renderLibrary({ courses: [], archived: [ON_DRIVE], account: 'signed_in' })
    const section = await screen.findByRole('region', { name: 'On Drive' })
    expect(within(section).getByText('Backend Fundamentals')).toBeInTheDocument()
    expect(within(section).getByText('8 chapters · 1.1 GB on Drive')).toBeInTheDocument()
    expect(screen.queryByText('No courses yet')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeInTheDocument()
  })

  it('shows the cover, or initials when it cannot be loaded', async () => {
    const archived = [{ ...ON_DRIVE, coverUrl: '/covers/c1' }]
    renderLibrary({ courses: [], archived, account: 'signed_in' })
    const section = await screen.findByRole('region', { name: 'On Drive' })
    const cover = within(section).getByRole('presentation')
    expect(cover).toHaveAttribute('src', '/covers/c1')
    fireEvent.error(cover)
    expect(within(section).getByText('BF')).toBeInTheDocument()
  })

  it('stays away while signed out of Google', async () => {
    renderLibrary({ courses: [], archived: [ON_DRIVE], account: 'signed_out' })
    expect(await screen.findByText('No courses yet')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'On Drive' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Refresh' })).not.toBeInTheDocument()
  })

  it('asks to sign in again once Google ended the session', async () => {
    renderLibrary({ courses: [], archived: [ON_DRIVE], account: 'expired' })
    const section = await screen.findByRole('region', { name: 'On Drive' })
    expect(within(section).getByRole('link', { name: 'Sign in again' })).toHaveAttribute(
      'href',
      '/settings/storage',
    )
    expect(screen.queryByText('No courses yet')).not.toBeInTheDocument()
  })

  it('does not call the library empty when the courses on Drive cannot be listed', async () => {
    renderLibrary({ courses: [], archived: undefined, account: 'signed_in' })
    expect(await screen.findByRole('alert')).toHaveTextContent('list the courses on Drive')
    expect(screen.queryByText('No courses yet')).not.toBeInTheDocument()
  })

  it('keeps the dialog open when the course moves back to the library', async () => {
    const server: Server = { courses: [], archived: [ON_DRIVE], account: 'signed_in' }
    const client = renderLibrary(server)
    fireEvent.click(await screen.findByRole('button', { name: /^Download/ }))
    expect(await screen.findByRole('checkbox', { name: /01 Intro/ })).toBeChecked()
    server.courses = [BACK_HERE]
    server.archived = [{ ...ON_DRIVE, isHere: true, awayChapters: 7 }]
    await client.invalidateQueries({ queryKey: QUERY_KEYS.courses })
    await client.invalidateQueries({ queryKey: QUERY_KEYS.archivedCourses })
    expect(await screen.findByText('Local 140 MB (1/8)')).toBeInTheDocument()
    expect(screen.getByText('Drive 1.1 GB')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'On Drive' })).not.toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Drive: Backend Fundamentals' })).toBeInTheDocument()
  })
})
