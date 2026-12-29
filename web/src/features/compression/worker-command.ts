const LOOPBACK_HOSTS: readonly string[] = ['localhost', '127.0.0.1', '[::1]']
const PLAIN_ORIGIN = /^https?:\/\/[A-Za-z0-9.:[\]-]+$/

// A page opened through a public https address or on the server itself says nothing about how other machines reach it.
export function reachableOrigin(page: Pick<Location, 'protocol' | 'hostname' | 'origin'>): string {
  return page.protocol === 'http:' && !LOOPBACK_HOSTS.includes(page.hostname) ? page.origin : ''
}

export function workerCommand(address: string, token: string): string | undefined {
  const origin = address.trim().replace(/\/+$/, '')
  if (!PLAIN_ORIGIN.test(origin)) return undefined
  return `curl -fsS ${origin}/api/compression/worker.sh | bash -s -- --token ${token}`
}
