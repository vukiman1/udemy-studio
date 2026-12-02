import type { LoginStatus, PastedLogin } from '../../api/types'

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
