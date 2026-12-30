import { describe, expect, it } from 'vitest'
import { WorkerSystem, reachableOrigin, workerCommand } from './worker-command'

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
    expect(workerCommand(' http://100.99.0.1:8765/ ', 'ABC', WorkerSystem.Unix)).toBe(
      'curl -fsS http://100.99.0.1:8765/api/compression/worker.sh | bash -s -- --token ABC',
    )
  })

  it('has one command for both cmd and PowerShell', () => {
    expect(workerCommand('https://studio.example.com', 'ABC', WorkerSystem.Windows)).toBe(
      'powershell -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create((irm https://studio.example.com/api/compression/worker.ps1))) -Token ABC"',
    )
  })

  it.each(['', '100.99.0.1:8765', 'http://x; rm -rf ~'])('gives none for %j', (address) => {
    expect(workerCommand(address, 'ABC', WorkerSystem.Windows)).toBeUndefined()
  })
})
