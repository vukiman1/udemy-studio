import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StorageSettingsPage } from './StorageSettingsPage'

function renderPage(usedBytes: number): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname
    const routes: Record<string, unknown> = {
      '/healthz': { status: 'ok', role: 'library' },
      '/api/storage': { configured: true, url: 'https://a.example.com/b', accessKeyIdHint: 'k1' },
      '/api/storage/usage': { usedBytes, quotaBytes: 10_000_000_000 },
      '/api/google': { state: 'signed_out' },
    }
    const body = routes[path]
    return Promise.resolve(
      body === undefined ? new Response(null, { status: 404 }) : Response.json(body),
    )
  })
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter>
        <StorageSettingsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('StorageSettingsPage', () => {
  it('offers to empty R2 only while something is stored there', async () => {
    renderPage(2_000_000_000)
    expect(await screen.findByRole('button', { name: /^Remove/ })).toBeEnabled()
  })

  it('has nothing to remove from an empty R2', async () => {
    renderPage(0)
    expect(await screen.findByText('Usage')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Remove/ })).not.toBeInTheDocument()
  })
})
