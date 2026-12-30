import { describe, expect, it } from 'vitest'
import type { Job, LoginStatus, PastedLogin } from '../../api/types'
import {
  courseHost,
  LoginNeed,
  loginNeed,
  LoginSourceKind,
  resolveLoginSource,
} from './login-source'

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

describe('loginNeed', () => {
  const rejected: Job = {
    id: 'job',
    courseUrl: `https://${HOST}/course/go/`,
    status: 'failed',
    errorKind: 'login',
    createdAt: '2026-12-20T00:00:00Z',
    failures: [],
    progress: {
      courseTitle: '',
      totalLectures: 0,
      finishedCount: 0,
      pendingSeconds: 0,
      doneSeconds: 0,
    },
  }

  it('asks for a login when none is usable', () => {
    const expired = { ...CHROME_STATUS, hosts: [{ host: HOST, isExpired: true }] }
    expect(loginNeed([], undefined, undefined)).toBe(LoginNeed.Missing)
    expect(loginNeed([], expired, undefined)).toBe(LoginNeed.Missing)
    expect(loginNeed([], CHROME_STATUS, undefined)).toBeUndefined()
  })

  it('asks again after Udemy turned a download away, until the token is replaced', () => {
    expect(loginNeed([PASTED], undefined, rejected)).toBe(LoginNeed.Rejected)
    const replaced = { ...PASTED, savedAt: '2026-12-21T00:00:00Z' }
    expect(loginNeed([replaced], undefined, rejected)).toBeUndefined()
  })
})
