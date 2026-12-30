import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import type { LearningBackup, LearningBackupStatus } from '../../api/types'
import { LearningBackupField } from './LearningBackupField'

const MINE: LearningBackup = {
  id: 'mine',
  modifiedAt: '2026-12-29T14:20:00',
  lectures: 312,
  notes: 45,
  isThisInstallation: true,
  isSuggested: false,
}
const NEWER: LearningBackup = {
  id: 'newer',
  modifiedAt: '2026-12-28T23:10:00',
  lectures: 318,
  notes: 1,
  isThisInstallation: false,
  isSuggested: true,
}

function renderField(
  status: LearningBackupStatus,
  backups: readonly LearningBackup[],
  address = '/',
): readonly string[] {
  const restored: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const { pathname } = new URL((input as Request).url)
    if (pathname === '/api/google/backup-status') return Promise.resolve(Response.json(status))
    if (pathname === '/api/google/backups') return Promise.resolve(Response.json(backups))
    restored.push(pathname)
    return Promise.resolve(Response.json({ lectures: 6, notes: 2 }))
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <LearningBackupField />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return restored
}

async function openDialog(): Promise<HTMLElement> {
  const restore = screen.getByRole('button', { name: 'Restore' })
  await vi.waitFor(() => {
    expect(restore).toBeEnabled()
  })
  fireEvent.click(restore)
  return screen.getByRole('dialog')
}

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal() {
    this.open = true
  }
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('LearningBackupField', () => {
  it('points at the backup to restore on an empty machine', async () => {
    renderField({}, [MINE, NEWER])
    expect(await screen.findByText('Backup found')).toBeInTheDocument()
    const dialog = await openDialog()
    expect(within(dialog).getByRole('radio', { name: /318 lectures · 1 note$/ })).toBeChecked()
  })

  it('restores the chosen backup and says what changed', async () => {
    const restored = renderField({ lastBackupAt: MINE.modifiedAt }, [MINE, NEWER])
    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('radio', { name: /312 lectures/ }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Restore' }))
    expect(await within(dialog).findByText('Restored · 6 lectures · 2 notes')).toBeInTheDocument()
    expect(restored).toEqual(['/api/google/backups/mine/restore'])
  })

  it('keeps the last backup time while showing a failure', async () => {
    renderField({ lastBackupAt: MINE.modifiedAt, failure: 'could not reach Google' }, [])
    expect(await screen.findByText('could not reach Google')).toBeInTheDocument()
    expect(screen.getByText('Backed up 29 Dec, 14:20')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restore' })).toBeDisabled()
  })

  it('opens again after a reload with a backup chosen', async () => {
    renderField({}, [MINE, NEWER], '/?dialog=restore-backup')
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getAllByRole('radio')[1]).toBeChecked()
  })
})
