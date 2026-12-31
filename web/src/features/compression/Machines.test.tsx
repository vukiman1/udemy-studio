import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type {
  CompressionConnectionRequest,
  CompressionMachine,
  CompressionMachineEvent,
  CompressionStagedVideo,
} from '../../api/types'
import { useState, type ReactElement } from 'react'
import { MachineDetail } from './MachineDetail'
import { ConnectMachine } from './ConnectMachine'
import { Machines } from './Machines'

const MAC_MINI: CompressionMachine = {
  id: 'mini',
  name: 'mac-mini',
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

const OFFLINE: CompressionMachine = { ...MAC_MINI, isOnline: false, videos: [] }

const REQUEST: CompressionConnectionRequest = {
  id: 'request-1',
  host: {
    name: 'Ans-Mac-mini',
    os: 'macOS 27.3',
    cpu: 'Apple M4',
    cores: 10,
    memoryBytes: 2 ** 34,
  },
  use: { cpuPercent: 35.4, freeMemoryBytes: 2 ** 33 },
  requestedAt: '2026-12-30T01:00:00Z',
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
  const [name, setName] = useState<string>()
  const [isConnecting, setIsConnecting] = useState(false)
  const showAll = (): void => {
    setName(undefined)
    setIsConnecting(false)
  }
  if (isConnecting) return <ConnectMachine onBack={showAll} onClose={vi.fn()} />
  if (name !== undefined) return <MachineDetail name={name} onBack={showAll} onClose={vi.fn()} />
  return (
    <Machines
      onOpen={setName}
      onConnect={() => {
        setIsConnecting(true)
      }}
    />
  )
}

interface ServedCompression {
  readonly machines?: readonly CompressionMachine[]
  readonly staged?: readonly CompressionStagedVideo[]
  readonly events?: readonly CompressionMachineEvent[]
  readonly requests?: readonly CompressionConnectionRequest[]
}

function renderMachines(served: ServedCompression): string[] {
  let { machines = [], staged = [], requests = [] } = served
  let acceptsRequests = true
  const changes: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const request = input as Request
    const { pathname } = new URL(request.url)
    if (pathname === '/api/compression/staged') return Response.json({ videos: staged })
    if (pathname === '/api/compression/events')
      return Response.json({ events: served.events ?? [] })
    if (request.method === 'GET') return Response.json({ machines, requests, acceptsRequests })
    if (pathname.startsWith('/api/compression/staged/')) {
      const { ids } = (await request.json()) as { ids: string[] }
      changes.push(`${pathname} ${ids.join(',')}`)
      staged = staged.filter((video) => !ids.includes(video.id))
      return Response.json({ failures: [] })
    }
    if (pathname.startsWith('/api/compression/requests')) {
      const body = await request.text()
      changes.push(`${request.method} ${pathname} ${body}`)
      if (request.method === 'PUT') acceptsRequests = body.includes('true')
      requests = []
      return new Response(null, { status: 204 })
    }
    changes.push(`${request.method} ${pathname}`)
    if (request.method === 'DELETE')
      machines = machines.filter((machine) => !pathname.endsWith(`/${machine.id}`))
    return new Response(null, { status: 204 })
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
    renderMachines({ machines: [MAC_MINI] })
    expect(await screen.findByText('Inner join')).toBeInTheDocument()
    await openMachine(/mac-mini/)
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '25')
    expect(screen.getByText('09 - Joins')).toBeInTheDocument()
    click('All machines')
    expect(screen.getByRole('button', { name: 'Connect a machine' })).toBeInTheDocument()
  })

  it('shows both videos a machine encodes at once', async () => {
    const videos = MAC_MINI.videos.map((video) => ({ ...video, state: 'encoding' as const }))
    renderMachines({ machines: [{ ...MAC_MINI, videos }] })
    await openMachine(/mac-mini/)
    expect(screen.getAllByRole('progressbar')).toHaveLength(2)
    expect(screen.getByText('Outer join')).toBeInTheDocument()
  })

  it('gives the same command for every machine, with nothing secret in it', async () => {
    const changes = renderMachines({})
    fireEvent.click(await screen.findByRole('button', { name: 'Connect a machine' }))
    fireEvent.change(screen.getByLabelText('Server address'), {
      target: { value: 'https://studio.example.com' },
    })
    expect(screen.getByText('irm https://studio.example.com/join | iex')).toBeInTheDocument()
    expect(screen.getByText('curl -fsS https://studio.example.com/join | bash')).toBeInTheDocument()
    expect(changes).toEqual([])
  })

  it('stops new machines from asking', async () => {
    const changes = renderMachines({})
    fireEvent.click(await screen.findByRole('button', { name: 'Connect a machine' }))
    fireEvent.click(await screen.findByRole('switch', { name: 'New machines can ask' }))
    await vi.waitFor(() => {
      const control = screen.getByRole('switch', { name: 'New machines can ask' })
      expect(control).not.toBeChecked()
      expect(control).toBeEnabled()
    })
    expect(changes).toEqual(['PUT /api/compression/requests {"acceptsRequests":false}'])
  })

  it('approves a waiting machine under the name on its card', async () => {
    const changes = renderMachines({ requests: [REQUEST] })
    expect(await screen.findByText('macOS 27.3 · Apple M4 · 10 cores · 16 GB')).toBeInTheDocument()
    expect(screen.getByText('CPU 35% busy · 8 of 16 GB free')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Office PC' } })
    click('Approve')
    await vi.waitFor(() => {
      expect(screen.queryByText('Wants to connect')).not.toBeInTheDocument()
    })
    expect(changes).toEqual([
      'POST /api/compression/requests/request-1 {"isApproved":true,"name":"Office PC"}',
    ])
  })

  it('rejects a waiting machine', async () => {
    const changes = renderMachines({ requests: [REQUEST] })
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
    await vi.waitFor(() => {
      expect(screen.queryByText('Wants to connect')).not.toBeInTheDocument()
    })
    expect(changes).toEqual(['POST /api/compression/requests/request-1 {"isApproved":false}'])
  })

  it('offers a known machine its name, and warns when it is running', async () => {
    renderMachines({
      machines: [
        OFFLINE,
        { ...MAC_MINI, id: 'pc', name: 'Office PC' },
        { ...OFFLINE, id: 'old', name: 'Old PC', host: REQUEST.host },
      ],
      requests: [{ ...REQUEST, knownAs: 'mac-mini' }],
    })
    const name = await screen.findByLabelText(/^Name/)
    expect(name).toHaveValue('mac-mini')
    expect(screen.getByText('Used before')).toBeInTheDocument()
    fireEvent.change(name, { target: { value: 'office pc' } })
    expect(screen.queryByText('Used before')).not.toBeInTheDocument()
    expect(screen.getByText('Online now · approving stops the other run')).toBeInTheDocument()
    fireEvent.change(name, { target: { value: 'Old PC' } })
    expect(screen.queryByText('Used before')).not.toBeInTheDocument()
    expect(
      screen.getByText('Name of another machine · approving takes its place'),
    ).toBeInTheDocument()
  })

  it('shows how busy and how warm a machine is while it encodes', async () => {
    renderMachines({
      machines: [
        { ...MAC_MINI, load: { cpuPercent: 85, encodePercent: 70, celsius: 57.2 } },
        { ...MAC_MINI, id: 'old', name: 'old-mac', load: { cpuPercent: 40, thermalState: 'warm' } },
      ],
    })
    await openMachine(/mac-mini/)
    expect(
      screen.getByText('CPU 85% · compression 70% · other apps 15% · 57°C'),
    ).toBeInTheDocument()
    click('All machines')
    await openMachine(/old-mac/)
    expect(screen.getByText('CPU 40% · Warm')).toBeInTheDocument()
  })

  it('removes a machine only after asking', async () => {
    const changes = renderMachines({ machines: [MAC_MINI] })
    await openMachine(/mac-mini/)
    click('More')
    click('Remove')
    expect(changes).toEqual([])
    click('Remove')
    expect(await screen.findByRole('button', { name: 'Connect a machine' })).toBeInTheDocument()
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
    const changes = renderMachines({ machines: [MAC_MINI], staged: [WAITING, changed] })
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
    const changes = renderMachines({ machines: [MAC_MINI], staged: [WAITING] })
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
    renderMachines({ staged: [WAITING] })
    expect(await screen.findByText('Removed')).toBeInTheDocument()
    await openMachine(/mac-mini/)
    expect(screen.getByRole('button', { name: 'Merge all' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More' })).not.toBeInTheDocument()
  })

  it('turns merging automatically on for one machine', async () => {
    const changes = renderMachines({ machines: [MAC_MINI] })
    await openMachine(/mac-mini/)
    fireEvent.click(screen.getByRole('switch', { name: 'Merge automatically' }))
    await vi.waitFor(() => {
      expect(changes).toEqual(['PATCH /api/compression/machines/mini'])
    })
  })

  it('tells what the machine did, page by page', async () => {
    const at = '2026-12-30T04:00:00Z'
    const none = { at, videos: 0, bytesBefore: 0, bytesAfter: 0 }
    renderMachines({
      machines: [MAC_MINI],
      events: [
        { ...none, kind: 'merged', videos: 8, bytesBefore: 2_000_000, bytesAfter: 1_000_000 },
        { ...none, kind: 'failed', videos: 1, lectureTitle: 'Upper', reason: 'ffmpeg crashed' },
        ...Array.from({ length: 8 }, () => ({ ...none, kind: 'disconnected' as const })),
        { ...none, kind: 'connected' },
      ],
    })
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
