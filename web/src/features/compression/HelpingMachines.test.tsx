import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { CompressionWorkers } from '../../api/types'
import { HelpingMachines } from './HelpingMachines'

const NONE: CompressionWorkers = { isEnabled: false, workers: [] }
const ENCODING: CompressionWorkers = {
  isEnabled: true,
  workers: [
    {
      name: 'mac-mini',
      isOnline: true,
      lastSeenAt: '2026-12-29T15:00:00Z',
      finished: 7,
      videos: [
        {
          courseId: 'sql',
          chapter: '09 - Joins',
          lectureTitle: 'Inner join',
          state: 'encoding',
          encodedSeconds: 30,
          lengthSeconds: 120,
        },
      ],
    },
  ],
}

function renderMachines(machines: CompressionWorkers): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const { pathname } = new URL((input as Request).url)
    return Promise.resolve(
      pathname === '/api/compression/worker-token'
        ? Response.json({ token: 'SECRET' }, { status: 201 })
        : Response.json(machines),
    )
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <HelpingMachines />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('HelpingMachines', () => {
  it('shows what each machine is encoding', async () => {
    renderMachines(ENCODING)
    expect(await screen.findByText('mac-mini')).toBeInTheDocument()
    expect(screen.getByText('Online')).toBeInTheDocument()
    expect(screen.getByText('7 done')).toBeInTheDocument()
    expect(screen.getByText('09 - Joins · Inner join (25%)')).toBeInTheDocument()
  })

  it('gives the command to run once the address is known', async () => {
    renderMachines(NONE)
    fireEvent.click(await screen.findByRole('button', { name: 'Add a machine' }))
    fireEvent.change(await screen.findByLabelText('Server address on Tailscale or the LAN'), {
      target: { value: 'http://100.99.0.1:8765' },
    })
    expect(
      screen.getByText(
        'curl -fsS http://100.99.0.1:8765/api/compression/worker.sh | bash -s -- --token SECRET',
      ),
    ).toBeInTheDocument()
  })
})
