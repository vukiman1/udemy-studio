import { describe, expect, it } from 'vitest'
import { MachineSystem, connectCommand, plainOrigin, reachableOrigin } from './connect-command'

describe('connect command', () => {
  it('is one line for each system', () => {
    const origin = plainOrigin(' https://studio.example.com/ ') ?? ''
    expect(connectCommand(origin, MachineSystem.Windows)).toBe(
      'irm https://studio.example.com/join | iex',
    )
    expect(connectCommand(origin, MachineSystem.Unix)).toBe(
      'curl -fsS https://studio.example.com/join | bash',
    )
  })

  it('takes no address that would mean something else to a shell', () => {
    expect(plainOrigin('https://studio.example.com/$(whoami)')).toBeUndefined()
    expect(plainOrigin('')).toBeUndefined()
  })

  it('asks for the address when the page was opened on the server itself', () => {
    expect(reachableOrigin({ hostname: 'localhost', origin: 'http://localhost:8765' })).toBe('')
    expect(reachableOrigin({ hostname: '100.99.0.1', origin: 'http://100.99.0.1:8765' })).toBe(
      'http://100.99.0.1:8765',
    )
  })
})
