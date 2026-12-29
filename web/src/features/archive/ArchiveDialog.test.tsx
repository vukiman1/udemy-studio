import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchiveChapter, ArchivePlan } from '../../api/types'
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

function renderDialog(plan: ArchivePlan): QueryClient {
  vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(Response.json(plan)))
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(QUERY_KEYS.archivedCourses, [])
  render(
    <QueryClientProvider client={client}>
      <ArchiveDialog courseId="c1" title="Backend" run={undefined} onClose={vi.fn()} />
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

describe('ArchiveDialog', () => {
  it('starts with the chapters that are missing or changed on Drive', async () => {
    renderDialog({ chapters: [MISSING, ARCHIVED, CHANGED], sharedPendingBytes: 0 })
    expect(await screen.findByRole('checkbox', { name: /01 Introduction/ })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: /02 Protocols/ })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: /03 HTTP/ })).toBeChecked()
    expect(screen.getByText('132 MB')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send to Drive' })).toBeEnabled()
  })

  it('cannot send more than the free space on Drive', async () => {
    renderDialog({ chapters: [MISSING, CHANGED], sharedPendingBytes: 0, freeBytes: 100_000_000 })
    const send = await screen.findByRole('button', { name: 'Send to Drive' })
    expect(send).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /01 Introduction/ }))
    expect(send).toBeEnabled()
  })

  it('says up to date when nothing is left to send', async () => {
    renderDialog({ chapters: [ARCHIVED], sharedPendingBytes: 0 })
    expect(await screen.findByRole('button', { name: 'Up to date' })).toBeDisabled()
  })

  it('still sends a changed chapter whose new files are empty', async () => {
    renderDialog({ chapters: [{ ...CHANGED, pendingBytes: 0 }], sharedPendingBytes: 0 })
    expect(await screen.findByRole('button', { name: 'Send to Drive' })).toBeEnabled()
  })

  it('has the library badges reloaded once Drive has been read', async () => {
    const client = renderDialog({ chapters: [ARCHIVED], sharedPendingBytes: 0 })
    await screen.findByRole('button', { name: 'Up to date' })
    expect(client.getQueryState(QUERY_KEYS.archivedCourses)?.isInvalidated).toBe(true)
  })
})
