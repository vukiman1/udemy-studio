const LOOPBACK_HOSTS: readonly string[] = ['localhost', '127.0.0.1', '[::1]']
const PLAIN_ORIGIN = /^https?:\/\/[A-Za-z0-9.:[\]-]+$/

// A page opened on the server itself says nothing about how other machines reach it.
export function reachableOrigin(page: Pick<Location, 'hostname' | 'origin'>): string {
  return LOOPBACK_HOSTS.includes(page.hostname) ? '' : page.origin
}

export enum WorkerSystem {
  Unix = 'unix',
  Windows = 'windows',
}

export function workerCommand(
  address: string,
  token: string,
  system: WorkerSystem,
): string | undefined {
  const origin = address.trim().replace(/\/+$/, '')
  if (!PLAIN_ORIGIN.test(origin)) return undefined
  // Works the same pasted into cmd and into PowerShell.
  if (system === WorkerSystem.Windows)
    return `powershell -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create((irm ${origin}/api/compression/worker.ps1))) -Token ${token}"`
  return `curl -fsS ${origin}/api/compression/worker.sh | bash -s -- --token ${token}`
}
