import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { CompressionMachine, CompressionStagedVideo } from '../../api/types'
import { Machines } from './Machines'

const MAC_MINI: CompressionMachine = {
  id: 'mini',
  name: 'mac-mini',
  hasToken: true,
  mergesAutomatically: false,
  isOnline: true,
  lastSeenAt: '2026-12-29T15:00:00Z',
  finished: 7,
  bytesBefore: 1_000_000_000,
  bytesAfter: 150_000_000,
  videos: [
    {
      courseId: 'sql',
      chapter: '09 - Joins',
      lectureTitle: 'Inner join',
      state: 'encoding',
      encodedSeconds: 30,
      lengthSeconds: 120,
    },
    {
      courseId: 'sql',
      chapter: '09 - Joins',
      lectureTitle: 'Outer join',
      state: 'waiting',
      encodedSeconds: 0,
      lengthSeconds: 60,
    },
  ],
}

const WAITING: CompressionStagedVideo = {
  id: 'staged-1',
  machineName: 'mac-mini',
  courseTitle: 'SQL',
  lectureId: 'lecture-1',
  chapter: '08 - Strings',
  lectureTitle: 'Trim',
  stagedAt: '2026-12-30T01:00:00Z',
  bytesBefore: 95_000_000,
  bytesAfter: 12_000_000,
}

// renderMachines serves the API from memory and returns the requests that changed something.
function renderMachines(
  initial: readonly CompressionMachine[],
  hasSharedToken = false,
  waiting: readonly CompressionStagedVideo[] = [],
): string[] {
  let staged = [...waiting]
  let machines = [...initial]
  const changes: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const request = input as Request
    const { pathname } = new URL(request.url)
    if (pathname === '/api/compression/staged') return Response.json({ videos: staged })
    if (request.method === 'GET') return Response.json({ hasSharedToken, machines })
    if (pathname.startsWith('/api/compression/staged/')) {
      const { ids } = (await request.json()) as { ids: string[] }
      changes.push(`${pathname} ${ids.join(',')}`)
      staged = staged.filter((video) => !ids.includes(video.id))
      return Response.json({ failures: [] })
    }
    changes.push(`${request.method} ${pathname}`)
    if (request.method === 'PATCH') return new Response(null, { status: 204 })
    if (pathname.endsWith('/token')) return Response.json({ token: 'SECRET' }, { status: 201 })
    if (request.method === 'DELETE') {
      machines = machines.filter((machine) => !pathname.endsWith(`/${machine.id}`))
      return new Response(null, { status: 204 })
    }
    const { name } = (await request.json()) as { name: string }
    const added: CompressionMachine = {
      id: 'new',
      name,
      hasToken: false,
      mergesAutomatically: false,
      isOnline: false,
      finished: 0,
      bytesBefore: 0,
      bytesAfter: 0,
      videos: [],
    }
    machines = [...machines, added]
    return Response.json(added, { status: 201 })
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <Machines />
    </QueryClientProvider>,
  )
  return changes
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('Machines', () => {
  it('opens a machine to show its progress', async () => {
    renderMachines([MAC_MINI])
    expect(await screen.findByText('09 - Joins · Inner join (25%)')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /mac-mini/ }))
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '25')
    expect(screen.getByText('Next on this machine: 1')).toBeInTheDocument()
    expect(screen.getByText('7 merged: 1 GB → 150 MB')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Machines' }))
    expect(screen.getByRole('button', { name: 'Add a machine' })).toBeInTheDocument()
  })

  it('adds a machine, then makes its token inside it', async () => {
    const changes = renderMachines([MAC_MINI])
    fireEvent.click(await screen.findByRole('button', { name: 'Add a machine' }))
    fireEvent.change(screen.getByLabelText('Name of the machine'), {
      target: { value: 'MacBook' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Create token' }))
    fireEvent.change(await screen.findByLabelText('Server address'), {
      target: { value: 'https://studio.example.com' },
    })
    expect(
      screen.getByText(
        'curl -fsS https://studio.example.com/api/compression/worker.sh | bash -s -- --token SECRET',
      ),
    ).toBeInTheDocument()
    expect(changes).toEqual([
      'POST /api/compression/machines',
      'POST /api/compression/machines/new/token',
    ])
  })

  it('removes a machine only after asking', async () => {
    const changes = renderMachines([MAC_MINI])
    fireEvent.click(await screen.findByRole('button', { name: /mac-mini/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(changes).toEqual([])
    fireEvent.click(screen.getByRole('button', { name: 'Remove machine' }))
    expect(await screen.findByRole('button', { name: 'Add a machine' })).toBeInTheDocument()
    expect(changes).toEqual(['DELETE /api/compression/machines/mini'])
    expect(screen.queryByText('mac-mini')).not.toBeInTheDocument()
  })

  it('merges only what can be merged, after asking', async () => {
    const changed = {
      ...WAITING,
      id: 'staged-2',
      lectureTitle: 'Upper',
      problem: 'the original changed',
    }
    const changes = renderMachines([MAC_MINI], false, [WAITING, changed])
    expect(await screen.findByText('2 waiting to merge')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /mac-mini/ }))
    expect(screen.getByText('Cannot merge: the original changed')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Merge all' }))
    expect(screen.getByText('Replace 1 original? This cannot be undone.')).toBeInTheDocument()
    expect(changes).toEqual([])
    fireEvent.click(screen.getByRole('button', { name: 'Merge' }))
    expect(await screen.findByText('Waiting to merge: 1')).toBeInTheDocument()
    expect(changes).toEqual(['/api/compression/staged/merge staged-1'])
  })

  it('compares both versions and discards one encode', async () => {
    const changes = renderMachines([MAC_MINI], false, [WAITING])
    fireEvent.click(await screen.findByRole('button', { name: /mac-mini/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Compare' }))
    expect(screen.getByLabelText('Compressed video')).toHaveAttribute(
      'src',
      '/api/compression/staged/staged-1/video',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Original' }))
    expect(screen.getByLabelText('Original video')).toHaveAttribute('src', '/media/lecture-1')
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }))
    fireEvent.click(screen.getByRole('button', { name: 'Discard it' }))
    await vi.waitFor(() => {
      expect(screen.queryByText('Trim')).not.toBeInTheDocument()
    })
    expect(changes).toEqual(['/api/compression/staged/discard staged-1'])
  })

  it('keeps showing what a removed machine left waiting', async () => {
    renderMachines([], false, [WAITING])
    expect(await screen.findByText('From machines removed since:')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Merge all' })).toBeInTheDocument()
  })

  it('offers to turn off the shared token only while it works', async () => {
    const changes = renderMachines([{ ...MAC_MINI, hasToken: false }], true)
    fireEvent.click(await screen.findByRole('button', { name: 'Turn off' }))
    await vi.waitFor(() => {
      expect(changes).toEqual(['DELETE /api/compression/shared-token'])
    })
  })
})
