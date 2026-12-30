import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchiveChapter, ArchiveDownload, ArchivePlan, ArchiveRun } from '../../api/types'
import { ArchiveDialog } from './ArchiveDialog'

const MISSING: ArchiveChapter = {
  dir: '01 Introduction',
  sizeBytes: 120_000_000,
  pendingBytes: 120_000_000,
  archived: false,
  changed: false,
}
const ARCHIVED: ArchiveChapter = {
  dir: '02 Protocols',
  sizeBytes: 480_000_000,
  pendingBytes: 0,
  archived: true,
  changed: false,
}
const CHANGED: ArchiveChapter = {
  dir: '03 HTTP',
  sizeBytes: 90_000_000,
  pendingBytes: 12_000_000,
  archived: true,
  changed: true,
}

const AWAY: ArchiveDownload = {
  dir: '04 Caching',
  sizeBytes: 300_000_000,
  pendingBytes: 300_000_000,
  missingFiles: 0,
}
const BROKEN: ArchiveDownload = {
  dir: '05 Security',
  sizeBytes: 200_000_000,
  pendingBytes: 200_000_000,
  missingFiles: 2,
}
const FAILED_DOWNLOAD: ArchiveRun = {
  courseId: 'c1',
  direction: 'download',
  state: 'failed',
  totalFiles: 10,
  sentFiles: 4,
  skippedFiles: 0,
  totalBytes: 300_000_000,
  sentBytes: 200_000_000,
  finishedChapters: 0,
}

function renderDialog(changes: Partial<ArchivePlan>, run?: ArchiveRun): QueryClient {
  const plan: ArchivePlan = {
    chapters: [ARCHIVED],
    sharedPendingBytes: 0,
    downloads: [],
    localFreeBytes: 1_000_000_000,
    ...changes,
  }
  vi.spyOn(globalThis, 'fetch').mockImplementation((request) =>
    Promise.resolve(
      Response.json(
        urlOf(request).endsWith('/remove') ? { chapters: 1, freedBytes: 480_000_000 } : plan,
      ),
    ),
  )
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(QUERY_KEYS.archivedCourses, [])
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ArchiveDialog courseId="c1" title="Backend" run={run} onClose={vi.fn()} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

function urlOf(request: RequestInfo | URL): string {
  return request instanceof Request ? request.url : String(request)
}

function removalRequests(): string[] {
  return vi
    .mocked(fetch)
    .mock.calls.map(([request]) => urlOf(request))
    .filter((url) => url.endsWith('/api/courses/c1/archive/remove'))
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function showModal(): void {
    this.open = true
  }
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ArchiveDialog', () => {
  it('starts with the chapters that are missing or changed on Drive', async () => {
    renderDialog({ chapters: [MISSING, ARCHIVED, CHANGED] })
    expect(await screen.findByRole('checkbox', { name: /01 Introduction/ })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: /02 Protocols/ })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: /03 HTTP/ })).toBeChecked()
    expect(screen.getByText('132 MB')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send to Drive' })).toBeEnabled()
  })

  it('cannot send more than the free space on Drive', async () => {
    renderDialog({ chapters: [MISSING, CHANGED], freeBytes: 100_000_000 })
    const send = await screen.findByRole('button', { name: 'Send to Drive' })
    expect(send).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /01 Introduction/ }))
    expect(send).toBeEnabled()
  })

  it('frees the space of a course that is all on Drive, after asking', async () => {
    renderDialog({ chapters: [ARCHIVED, { ...ARCHIVED, dir: '06 Queues' }] })
    fireEvent.click(await screen.findByRole('button', { name: 'Free up 960 MB' }))
    expect(screen.getByText(/^Remove 2 chapters from this machine/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: /06 Queues/ }))
    expect(screen.queryByText(/from this machine\?/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Free up 480 MB' }))
    expect(removalRequests()).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('Removed 1 chapter · 480 MB')).toBeInTheDocument()
    expect(removalRequests()).toHaveLength(1)
  })

  it('does not offer to free space while chapters are left to send', async () => {
    renderDialog({ chapters: [ARCHIVED, MISSING] })
    expect(await screen.findByRole('button', { name: 'Send to Drive' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: /Free up/ })).not.toBeInTheDocument()
  })

  it('still sends a changed chapter whose new files are empty', async () => {
    renderDialog({ chapters: [{ ...CHANGED, pendingBytes: 0 }] })
    expect(await screen.findByRole('button', { name: 'Send to Drive' })).toBeEnabled()
  })

  it('offers only the chapters that are not on this machine', async () => {
    renderDialog({ chapters: [MISSING, ARCHIVED], downloads: [AWAY] })
    fireEvent.click(await screen.findByRole('radio', { name: 'Download' }))
    expect(screen.queryByRole('checkbox', { name: /02 Protocols/ })).not.toBeInTheDocument()
    const download = screen.getByRole('button', { name: 'Download' })
    expect(download).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /04 Caching/ }))
    fireEvent.click(download)
    await vi.waitFor(() => {
      const sent = vi.mocked(fetch).mock.calls.map(([request]) => (request as Request).url)
      expect(sent.some((url) => url.endsWith('/api/courses/c1/archive/download'))).toBe(true)
    })
  })

  it('opens on Download when nothing is left to send', async () => {
    renderDialog({ downloads: [AWAY] })
    expect(await screen.findByRole('radio', { name: 'Download' })).toBeChecked()
  })

  it('stays on Download after a download failed, even with chapters left to send', async () => {
    renderDialog({ chapters: [MISSING], downloads: [AWAY] }, FAILED_DOWNLOAD)
    expect(await screen.findByRole('radio', { name: 'Download' })).toBeChecked()
  })

  it('needs space only for what an earlier download did not fetch', async () => {
    renderDialog({
      downloads: [{ ...AWAY, pendingBytes: 100_000_000 }],
      localFreeBytes: 150_000_000,
    })
    fireEvent.click(await screen.findByRole('checkbox', { name: /04 Caching/ }))
    expect(screen.getByRole('button', { name: 'Download' })).toBeEnabled()
  })

  it('cannot pick a chapter with files missing on Drive', async () => {
    renderDialog({ downloads: [AWAY, BROKEN] })
    expect(await screen.findByRole('checkbox', { name: /05 Security.*2 missing/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'All' }))
    expect(screen.getByRole('checkbox', { name: /04 Caching/ })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: /05 Security/ })).not.toBeChecked()
  })

  it('cannot download more than the free space here', async () => {
    renderDialog({ downloads: [AWAY], localFreeBytes: 100_000_000 })
    fireEvent.click(await screen.findByRole('checkbox', { name: /04 Caching/ }))
    expect(screen.getByRole('button', { name: 'Download' })).toBeDisabled()
  })

  it('starts with every chapter picked when the course is only on Drive', async () => {
    renderDialog({ chapters: [], downloads: [AWAY, BROKEN] })
    expect(await screen.findByRole('checkbox', { name: /04 Caching/ })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: /05 Security/ })).not.toBeChecked()
    expect(screen.queryByRole('radio')).not.toBeInTheDocument()
  })

  it('removes only after a second click, and asks again when the choice changes', async () => {
    const second: ArchiveChapter = { ...ARCHIVED, dir: '06 Queues' }
    renderDialog({ chapters: [ARCHIVED, second] })
    fireEvent.click(await screen.findByRole('radio', { name: 'Remove' }))
    expect(screen.getByRole('button', { name: 'Remove from this machine' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /02 Protocols/ }))
    fireEvent.click(screen.getByRole('checkbox', { name: /06 Queues/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove from this machine' }))
    expect(screen.getByRole('button', { name: 'Remove 2 chapters?' })).toBeEnabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /06 Queues/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove from this machine' }))
    expect(removalRequests()).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Remove 1 chapter?' }))
    expect(await screen.findByText('Removed 1 chapter · 480 MB')).toBeInTheDocument()
    expect(removalRequests()).toHaveLength(1)
  })

  it('does not take a double click for a confirmation', async () => {
    renderDialog({ chapters: [ARCHIVED] })
    fireEvent.click(await screen.findByRole('radio', { name: 'Remove' }))
    fireEvent.click(screen.getByRole('checkbox', { name: /02 Protocols/ }))
    const button = screen.getByRole('button', { name: 'Remove from this machine' })
    fireEvent.click(button, { detail: 1 })
    fireEvent.click(button, { detail: 2 })
    expect(screen.getByRole('button', { name: 'Remove 1 chapter?' })).toBeEnabled()
    expect(removalRequests()).toHaveLength(0)
  })

  it('cannot remove a chapter that changed or is not on Drive', async () => {
    renderDialog({ chapters: [MISSING, ARCHIVED, CHANGED] })
    fireEvent.click(await screen.findByRole('radio', { name: 'Remove' }))
    expect(screen.getByRole('checkbox', { name: /01 Introduction.*Not on Drive/ })).toBeDisabled()
    expect(screen.getByRole('checkbox', { name: /03 HTTP.*Changed/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'All' }))
    expect(screen.getAllByRole('checkbox', { checked: true })).toHaveLength(1)
  })

  it('has the library badges reloaded once Drive has been read', async () => {
    const client = renderDialog({ chapters: [ARCHIVED] })
    await screen.findByRole('button', { name: 'Free up 480 MB' })
    expect(client.getQueryState(QUERY_KEYS.archivedCourses)?.isInvalidated).toBe(true)
  })
})
