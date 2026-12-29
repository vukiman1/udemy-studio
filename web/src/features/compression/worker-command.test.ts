import { describe, expect, it } from 'vitest'
import { reachableOrigin, workerCommand } from './worker-command'

describe('reachableOrigin', () => {
  it.each([
    ['http://100.99.0.1:8765', 'http://100.99.0.1:8765'],
    ['http://localhost:8765', ''],
    ['https://studio.example.com', 'https://studio.example.com'],
  ])('reads %s as %j', (url, expected) => {
    expect(reachableOrigin(new URL(url) as unknown as Location)).toBe(expected)
  })
})

describe('workerCommand', () => {
  it('fetches the script from the address with the token', () => {
    expect(workerCommand(' http://100.99.0.1:8765/ ', 'ABC')).toBe(
      'curl -fsS http://100.99.0.1:8765/api/compression/worker.sh | bash -s -- --token ABC',
    )
  })

  it.each(['', '100.99.0.1:8765', 'http://x; rm -rf ~'])('gives none for %j', (address) => {
    expect(workerCommand(address, 'ABC')).toBeUndefined()
  })
})
