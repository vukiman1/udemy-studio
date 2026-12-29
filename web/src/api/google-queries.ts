import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { apiClient } from './client'
import { ApiRequestError, QUERY_KEYS } from './queries'
import type { GoogleAccount, GoogleUsage } from './types'

const NO_CONTENT = 204
const CONFLICT = 409
const APPROVAL_POLL_MS = 2_000

export function useGoogleAccount(isEnabled = true): UseQueryResult<GoogleAccount> {
  return useQuery({
    queryKey: QUERY_KEYS.googleAccount,
    enabled: isEnabled,
    refetchInterval: (query) => (query.state.data?.state === 'waiting' ? APPROVAL_POLL_MS : false),
    queryFn: async () => {
      const { data, response } = await apiClient.GET('/api/google')
      if (data === undefined) throw new ApiRequestError('load the Google account', response.status)
      return data
    },
  })
}

export function useGoogleUsage(): UseQueryResult<GoogleUsage | null> {
  return useQuery({
    queryKey: QUERY_KEYS.googleUsage,
    queryFn: async ({ client }) => {
      const { data, error, response } = await apiClient.GET('/api/google/usage')
      if (response.status === NO_CONTENT) return null
      if (response.status === CONFLICT)
        void client.invalidateQueries({ queryKey: QUERY_KEYS.googleAccount, exact: true })
      if (data === undefined)
        throw new ApiRequestError('measure Google Drive', response.status, error?.detail)
      return data
    },
  })
}

export async function startGoogleSignIn(): Promise<GoogleAccount> {
  const { data, error, response } = await apiClient.POST('/api/google/sign-in')
  if (data === undefined)
    throw new ApiRequestError('sign in with Google', response.status, error.detail)
  return data
}

export async function cancelGoogleSignIn(): Promise<void> {
  const { response } = await apiClient.DELETE('/api/google/sign-in')
  if (!response.ok) throw new ApiRequestError('cancel the Google sign-in', response.status)
}

export async function signOutOfGoogle(): Promise<void> {
  const { response } = await apiClient.DELETE('/api/google')
  if (!response.ok) throw new ApiRequestError('sign out of Google', response.status)
}
