import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ConnectionRequestToast } from './ConnectionRequestToast'

const MACHINE = {
  id: 'mini',
  name: 'Mac mini',
  mergesAutomatically: false,
  isOnline: false,
  finished: 0,
  bytesBefore: 0,
  bytesAfter: 0,
  videos: [],
}

const REQUEST = {
  id: 'request-1',
  host: { name: 'mac-mini', os: 'windows', cores: 8 },
  requestedAt: '2026-12-30T01:00:00Z',
}

function renderToast(role: 'library' | 'cloud'): string[] {
  const paths: string[] = []
  let isWaiting = true
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const { pathname } = new URL((input as Request).url)
    paths.push(pathname)
    if (pathname === '/healthz')
      return Promise.resolve(Response.json({ status: 'ok', version: 'test', role }))
    if (pathname.startsWith('/api/compression/requests/')) {
      isWaiting = false
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    const machines = [isWaiting ? { ...MACHINE, request: REQUEST } : MACHINE]
    return Promise.resolve(Response.json({ machines }))
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <ConnectionRequestToast />
    </QueryClientProvider>,
  )
  return paths
}

describe('ConnectionRequestToast', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('shows a waiting machine until it is answered', async () => {
    const paths = renderToast('library')
    expect(await screen.findByText('Mac mini wants to connect')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Approve' }))
    await vi.waitFor(() => {
      expect(screen.queryByText('Mac mini wants to connect')).not.toBeInTheDocument()
    })
    expect(paths).toContain('/api/compression/requests/request-1')
  })

  it('asks nothing of a copy that does not compress', async () => {
    const paths = renderToast('cloud')
    await vi.waitFor(() => {
      expect(paths).toEqual(['/healthz'])
    })
  })
})
