import type { Job, LoginStatus, PastedLogin } from '../../api/types'

export enum LoginSourceKind {
  PastedToken = 'pasted-token',
  Chrome = 'chrome',
  None = 'none',
}

export type LoginSource =
  | { readonly kind: LoginSourceKind.PastedToken; readonly login: PastedLogin }
  | {
      readonly kind: LoginSourceKind.Chrome
      readonly profileName: string
      readonly isExpired: boolean
    }
  | { readonly kind: LoginSourceKind.None }

export function courseHost(courseUrl: string): string | undefined {
  try {
    return new URL(courseUrl.trim()).hostname.toLowerCase()
  } catch {
    return undefined
  }
}

// Mirrors the server: a token pasted for the portal wins over the selected Chrome profile.
export function resolveLoginSource(
  host: string,
  pastedLogins: readonly PastedLogin[],
  status: LoginStatus | undefined,
): LoginSource {
  const login = pastedLogins.find((pasted) => pasted.host === host)
  if (login !== undefined) return { kind: LoginSourceKind.PastedToken, login }
  const chromeHost = status?.hosts.find((candidate) => candidate.host === host)
  if (status?.profile === undefined || chromeHost === undefined)
    return { kind: LoginSourceKind.None }
  return {
    kind: LoginSourceKind.Chrome,
    profileName: status.profile.name,
    isExpired: chromeHost.isExpired,
  }
}

export function describeLoginSource(host: string, source: LoginSource): string {
  switch (source.kind) {
    case LoginSourceKind.PastedToken:
      return `Uses the pasted token ${source.login.preview} (${source.login.userName})`
    case LoginSourceKind.Chrome:
      return source.isExpired
        ? `Chrome profile ${source.profileName} is expired for ${host}`
        : `Uses the Chrome profile ${source.profileName}`
    case LoginSourceKind.None:
      return `No login for ${host}`
  }
}

// loginProblem is worth showing in the list; which login a course uses is not.
export function loginProblem(
  courseUrl: string,
  pastedLogins: readonly PastedLogin[] | undefined,
  status: LoginStatus | undefined,
): string | undefined {
  const host = courseHost(courseUrl)
  if (host === undefined || pastedLogins === undefined || status === undefined) return undefined
  const source = resolveLoginSource(host, pastedLogins, status)
  const isUsable =
    source.kind === LoginSourceKind.PastedToken ||
    (source.kind === LoginSourceKind.Chrome && !source.isExpired)
  return isUsable ? undefined : describeLoginSource(host, source)
}

export enum LoginNeed {
  Missing = 'missing',
  Rejected = 'rejected',
}

// Whether a pasted token still works is only known once Udemy turns a download away.
export function loginNeed(
  pastedLogins: readonly PastedLogin[],
  status: LoginStatus | undefined,
  newestJob: Job | undefined,
): LoginNeed | undefined {
  if (usableLogins(pastedLogins, status) === 0) return LoginNeed.Missing
  if (newestJob?.errorKind !== 'login') return undefined
  const host = courseHost(newestJob.courseUrl)
  const isReplaced = pastedLogins.some(
    (login) => login.host === host && Date.parse(login.savedAt) > Date.parse(newestJob.createdAt),
  )
  return isReplaced ? undefined : LoginNeed.Rejected
}

export function usableLogins(
  pastedLogins: readonly PastedLogin[],
  status: LoginStatus | undefined,
): number {
  const hosts = (status?.hosts ?? []).filter((host) => !host.isExpired).map(({ host }) => host)
  return new Set([...pastedLogins.map(({ host }) => host), ...hosts]).size
}
