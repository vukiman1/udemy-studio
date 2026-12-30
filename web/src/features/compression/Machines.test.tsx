import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type {
  CompressionMachine,
  CompressionMachineEvent,
  CompressionStagedVideo,
} from '../../api/types'
import { useState, type ReactElement } from 'react'
import { MachineDetail } from './MachineDetail'
import { Machines, type OpenMachine } from './Machines'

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

function MachinePages(): ReactElement {
  const [open, setOpen] = useState<OpenMachine>()
  if (open === undefined) return <Machines onOpen={setOpen} />
  return (
    <MachineDetail
      open={open}
      onBack={() => {
        setOpen(undefined)
      }}
      onClose={vi.fn()}
    />
  )
}

// renderMachines serves the API from memory and returns the requests that changed something.
function renderMachines(
  initial: readonly CompressionMachine[],
  hasSharedToken = false,
  waiting: readonly CompressionStagedVideo[] = [],
  events: readonly CompressionMachineEvent[] = [],
): string[] {
  let staged = [...waiting]
  let machines = [...initial]
  const changes: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const request = input as Request
    const { pathname } = new URL(request.url)
    if (pathname === '/api/compression/staged') return Response.json({ videos: staged })
    if (pathname === '/api/compression/events') return Response.json({ events })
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
      <MachinePages />
    </QueryClientProvider>,
  )
  return changes
}

afterEach(() => {
  vi.restoreAllMocks()
})

async function openMachine(name: RegExp): Promise<void> {
  fireEvent.click(await screen.findByRole('button', { name }))
  await screen.findByRole('button', { name: 'All machines' })
}

function click(name: string): void {
  fireEvent.click(screen.getByRole('button', { name }))
}

describe('Machines', () => {
  it('opens a machine to show its progress, and goes back', async () => {
    renderMachines([MAC_MINI])
    expect(await screen.findByText('Inner join')).toBeInTheDocument()
    await openMachine(/mac-mini/)
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '25')
    expect(screen.getByText('09 - Joins')).toBeInTheDocument()
    click('All machines')
    expect(screen.getByRole('button', { name: 'Add a machine' })).toBeInTheDocument()
  })

  it('adds a machine and shows its command right away', async () => {
    const changes = renderMachines([MAC_MINI], true)
    fireEvent.click(await screen.findByRole('button', { name: 'Add a machine' }))
    fireEvent.change(screen.getByLabelText('Name of the machine'), { target: { value: 'PC' } })
    click('Add')
    fireEvent.change(await screen.findByLabelText('Server address'), {
      target: { value: 'https://studio.example.com' },
    })
    expect(
      screen.getByText(
        'curl -fsS https://studio.example.com/api/compression/worker.sh | bash -s -- --token SECRET',
      ),
    ).toBeInTheDocument()
    click('Windows')
    expect(screen.getByText(/worker\.ps1.* -Token SECRET/)).toBeInTheDocument()
    expect(changes).toEqual([
      'POST /api/compression/machines',
      'POST /api/compression/machines/new/token',
    ])
  })

  it('makes a new command only after asking, and keeps it until the machine is seen again', async () => {
    const changes = renderMachines([MAC_MINI])
    await openMachine(/mac-mini/)
    expect(screen.queryByText('Shown only once')).not.toBeInTheDocument()
    click('More')
    click('New command')
    expect(changes).toEqual([])
    click('Make new command')
    fireEvent.change(await screen.findByLabelText('Server address'), {
      target: { value: 'https://studio.example.com' },
    })
    expect(await screen.findByText(/--token SECRET/)).toBeInTheDocument()
    expect(changes).toEqual(['POST /api/compression/machines/mini/token'])
  })

  it('removes a machine only after asking', async () => {
    const changes = renderMachines([MAC_MINI])
    await openMachine(/mac-mini/)
    click('More')
    click('Remove')
    expect(changes).toEqual([])
    click('Remove')
    expect(await screen.findByRole('button', { name: 'Add a machine' })).toBeInTheDocument()
    expect(changes).toEqual(['DELETE /api/compression/machines/mini'])
    await vi.waitFor(() => {
      expect(screen.queryByText('mac-mini')).not.toBeInTheDocument()
    })
  })

  it('merges only what can be merged, after asking', async () => {
    const changed = {
      ...WAITING,
      id: 'staged-2',
      lectureTitle: 'Upper',
      problem: 'the original changed',
    }
    const changes = renderMachines([MAC_MINI], false, [WAITING, changed])
    expect(await screen.findByText('2 to merge')).toBeInTheDocument()
    await openMachine(/mac-mini/)
    expect(screen.getByText('1 video ready to merge')).toBeInTheDocument()
    expect(screen.getByText('Cannot merge: the original changed')).toBeInTheDocument()
    click('Merge all')
    expect(screen.getByText('Replace 1 original? This cannot be undone.')).toBeInTheDocument()
    expect(changes).toEqual([])
    click('Replace')
    await vi.waitFor(() => {
      expect(screen.queryByText('Trim')).not.toBeInTheDocument()
    })
    expect(screen.getByText('Upper')).toBeInTheDocument()
    expect(changes).toEqual(['/api/compression/staged/merge staged-1'])
  })

  it('compares both versions and discards one encode after asking', async () => {
    const changes = renderMachines([MAC_MINI], false, [WAITING])
    await openMachine(/mac-mini/)
    click('Compare')
    expect(screen.getByLabelText('Compressed video')).toHaveAttribute(
      'src',
      '/api/compression/staged/staged-1/video',
    )
    click('Original')
    expect(screen.getByLabelText('Original video')).toHaveAttribute('src', '/media/lecture-1')
    click('Discard Trim')
    expect(changes).toEqual([])
    click('Discard')
    await vi.waitFor(() => {
      expect(screen.queryByText('Trim')).not.toBeInTheDocument()
    })
    expect(changes).toEqual(['/api/compression/staged/discard staged-1'])
  })

  it('keeps what a removed machine left to merge', async () => {
    renderMachines([], false, [WAITING])
    expect(await screen.findByText('Removed')).toBeInTheDocument()
    await openMachine(/mac-mini/)
    expect(screen.getByRole('button', { name: 'Merge all' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More' })).not.toBeInTheDocument()
  })

  it('turns merging automatically on for one machine', async () => {
    const changes = renderMachines([MAC_MINI])
    await openMachine(/mac-mini/)
    fireEvent.click(screen.getByRole('switch', { name: 'Merge automatically' }))
    await vi.waitFor(() => {
      expect(changes).toEqual(['PATCH /api/compression/machines/mini'])
    })
  })

  it('turns off the shared token only after asking', async () => {
    const changes = renderMachines([{ ...MAC_MINI, hasToken: false }], true)
    fireEvent.click(await screen.findByRole('button', { name: 'Turn off' }))
    expect(changes).toEqual([])
    click('Turn off')
    await vi.waitFor(() => {
      expect(changes).toEqual(['DELETE /api/compression/shared-token'])
    })
  })

  it('tells what the machine did, page by page', async () => {
    const at = '2026-12-30T04:00:00Z'
    const none = { at, videos: 0, bytesBefore: 0, bytesAfter: 0 }
    renderMachines(
      [MAC_MINI],
      false,
      [],
      [
        { ...none, kind: 'merged', videos: 8, bytesBefore: 2_000_000, bytesAfter: 1_000_000 },
        { ...none, kind: 'failed', videos: 1, lectureTitle: 'Upper', reason: 'ffmpeg crashed' },
        ...Array.from({ length: 8 }, () => ({ ...none, kind: 'disconnected' as const })),
        { ...none, kind: 'connected' },
      ],
    )
    await openMachine(/mac-mini/)
    fireEvent.click(await screen.findByText('History'))
    expect(screen.getByText('Merged 8 videos · 2 MB → 1 MB')).toBeInTheDocument()
    expect(screen.getByText('Failed Upper: ffmpeg crashed')).toBeInTheDocument()
    expect(screen.queryByText('Connected')).not.toBeInTheDocument()
    click('Older')
    expect(screen.getByText('Connected')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Older' })).toBeDisabled()
  })
})
