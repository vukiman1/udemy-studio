import { describe, expect, it } from 'vitest'
import type { LoginStatus, PastedLogin } from '../../api/types'
import { courseHost, LoginSourceKind, resolveLoginSource } from './login-source'

const HOST = 'acme.udemy.com'
const PASTED: PastedLogin = {
  host: HOST,
  userName: 'Learner',
  preview: 'Bp+i******3joU',
  savedAt: '2026-12-02T00:00:00Z',
}
const CHROME_STATUS: LoginStatus = {
  profile: { dir: 'Profile 4', name: 'work', udemyHosts: [HOST], selected: true },
  hosts: [{ host: HOST, isExpired: false }],
}

describe('resolveLoginSource', () => {
  it('prefers a pasted token over the Chrome profile for the same portal', () => {
    expect(resolveLoginSource(HOST, [PASTED], CHROME_STATUS).kind).toBe(LoginSourceKind.PastedToken)
  })

  it('falls back to the Chrome profile when no token is pasted for the portal', () => {
    expect(resolveLoginSource(HOST, [], CHROME_STATUS).kind).toBe(LoginSourceKind.Chrome)
  })

  it('reports no login when neither source knows the portal', () => {
    expect(resolveLoginSource('other.udemy.com', [PASTED], CHROME_STATUS).kind).toBe(
      LoginSourceKind.None,
    )
  })
})

describe('courseHost', () => {
  it('reads the portal from a course link and ignores text that is not a link', () => {
    expect(courseHost(' https://Acme.udemy.com/course/go/learn/ ')).toBe(HOST)
    expect(courseHost('not a link')).toBeUndefined()
  })
})
