const LOOPBACK_HOSTS: readonly string[] = ['localhost', '127.0.0.1', '[::1]']
const PLAIN_ORIGIN = /^https?:\/\/[A-Za-z0-9.:[\]-]+$/

export enum MachineSystem {
  Windows = 'windows',
  Unix = 'unix',
}

export function reachableOrigin(page: Pick<Location, 'hostname' | 'origin'>): string {
  return LOOPBACK_HOSTS.includes(page.hostname) ? '' : page.origin
}

export function plainOrigin(address: string): string | undefined {
  const origin = address.trim().replace(/\/+$/, '')
  return PLAIN_ORIGIN.test(origin) ? origin : undefined
}

export function connectCommand(origin: string, system: MachineSystem): string {
  return system === MachineSystem.Windows
    ? `irm ${origin}/join | iex`
    : `curl -fsS ${origin}/join | bash`
}
