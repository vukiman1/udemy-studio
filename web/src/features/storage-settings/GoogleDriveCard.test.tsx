import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { GoogleAccount, GoogleUsage } from '../../api/types'
import { GoogleDriveCard } from './GoogleDriveCard'

const VERIFICATION_URL = 'https://www.google.com/device'
const USED_BYTES = 40_802_189_312
const SIGNED_OUT: GoogleAccount = { state: 'signed_out' }
const WAITING: GoogleAccount = {
  state: 'waiting',
  userCode: 'GQVQ-JKEC',
  verificationUrl: VERIFICATION_URL,
}
const SIGNED_IN: GoogleAccount = { state: 'signed_in', email: 'learner@example.com' }
const EXPIRED: GoogleAccount = { ...SIGNED_IN, state: 'expired' }
const APPROVAL_TIMEOUT_MS = 4_000

function waitingForApproval(): Response {
  return Response.json(WAITING, { status: 202 })
}

function conflict(): Response {
  return Response.json({ title: 'Conflict', status: 409, detail: 'conflict' }, { status: 409 })
}

function renderCard(
  accounts: readonly GoogleAccount[],
  usage: () => Response,
  signIn: () => Response = waitingForApproval,
): void {
  const remaining = [...accounts]
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const request = input as Request
    const { pathname } = new URL(request.url)
    if (pathname === '/api/google/sign-in') return Promise.resolve(signIn())
    if (pathname === '/api/google/usage') return Promise.resolve(usage())
    if (pathname === '/api/google/backup-status') return Promise.resolve(Response.json({}))
    if (pathname === '/api/google/backups') return Promise.resolve(Response.json([]))
    const account = remaining.length > 1 ? remaining.shift() : remaining[0]
    return Promise.resolve(Response.json(account))
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <GoogleDriveCard />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function usageOf(usage: GoogleUsage): () => Response {
  return () => Response.json(usage)
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('GoogleDriveCard', () => {
  it('shows the code to type after pressing sign in', async () => {
    renderCard([SIGNED_OUT], usageOf({ usedBytes: 0 }))
    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Google' }))
    expect(await screen.findByText('GQVQ-JKEC')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open Google' })).toHaveAttribute(
      'href',
      VERIFICATION_URL,
    )
  })

  it('shows the account and usage once signed in', async () => {
    renderCard([SIGNED_IN], usageOf({ usedBytes: USED_BYTES, quotaBytes: 214_748_364_800 }))
    expect(await screen.findByText('40.8 / 214.7 GB')).toBeInTheDocument()
    expect(screen.getByText('learner@example.com')).toBeInTheDocument()
  })

  it('moves on by itself once Google approves', async () => {
    renderCard([WAITING, SIGNED_IN], usageOf({ usedBytes: USED_BYTES }))
    expect(await screen.findByText('GQVQ-JKEC')).toBeInTheDocument()
    expect(
      await screen.findByText('learner@example.com', undefined, { timeout: APPROVAL_TIMEOUT_MS }),
    ).toBeInTheDocument()
  })

  it('shows the account when another device already signed in', async () => {
    renderCard([SIGNED_OUT, SIGNED_IN], usageOf({ usedBytes: USED_BYTES }), conflict)
    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Google' }))
    expect(await screen.findByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  })

  it('shows only the used space when the account has no limit', async () => {
    renderCard([SIGNED_IN], usageOf({ usedBytes: USED_BYTES }))
    expect(await screen.findByText('40.8 GB')).toBeInTheDocument()
  })

  it('offers to sign in again when Google ended the session', async () => {
    renderCard([SIGNED_IN, EXPIRED], conflict)
    expect(await screen.findByRole('button', { name: 'Sign in again' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
    expect(screen.getByText('learner@example.com')).toBeInTheDocument()
  })
})
