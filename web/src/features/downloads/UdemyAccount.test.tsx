import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { PastedLogin } from '../../api/types'
import { UdemyAccount } from './UdemyAccount'

const LOGIN: PastedLogin = {
  host: 'acme.udemy.com',
  userName: 'Learner',
  preview: 'Bp+i******3joU',
  savedAt: '2026-12-02T00:00:00Z',
}

function renderAccount(logins: readonly PastedLogin[]): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const { pathname } = new URL((input as Request).url)
    if (pathname === '/api/downloads/tokens') return Promise.resolve(Response.json(logins))
    if (pathname === '/api/downloads/status') return Promise.resolve(Response.json({ hosts: [] }))
    return Promise.resolve(Response.json([]))
  })
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <UdemyAccount />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('UdemyAccount', () => {
  it('stays folded while there is a login, and opens on a click', async () => {
    renderAccount([LOGIN])
    expect(await screen.findByText('1 login')).toBeVisible()
    expect(screen.getByText('Pasted tokens')).not.toBeVisible()
    fireEvent.click(screen.getByText('Udemy account'))
    expect(screen.getByText('Pasted tokens')).toBeVisible()
  })

  it('opens by itself when there is no login', async () => {
    renderAccount([])
    expect(await screen.findByText('No login')).toBeVisible()
    expect(screen.getByText('Pasted tokens')).toBeVisible()
  })
})
