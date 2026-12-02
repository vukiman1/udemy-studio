import { useEffect, useRef, useState, type RefObject } from 'react'

interface TokenFormState {
  readonly host: string
  readonly token: string
  readonly isOpen: boolean
  readonly isHostLocked: boolean
  readonly hostInputRef: RefObject<HTMLInputElement | null>
  readonly tokenInputRef: RefObject<HTMLInputElement | null>
  readonly setHost: (value: string) => void
  readonly setToken: (value: string) => void
  readonly open: (host: string) => void
  readonly close: () => void
}

// Opening with a host locks it, so a replacement can only target the portal it was opened for.
export function useTokenForm(): TokenFormState {
  const [host, setHost] = useState('')
  const [token, setToken] = useState('')
  const [isOpen, setIsOpen] = useState(false)
  const [isHostLocked, setIsHostLocked] = useState(false)
  const hostInputRef = useRef<HTMLInputElement>(null)
  const tokenInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!isOpen) return
    const field = isHostLocked ? tokenInputRef : hostInputRef
    field.current?.focus()
  }, [isOpen, isHostLocked])

  return {
    host,
    token,
    isOpen,
    isHostLocked,
    hostInputRef,
    tokenInputRef,
    setHost,
    setToken,
    open: (nextHost) => {
      setHost(nextHost)
      setIsHostLocked(nextHost !== '')
      setIsOpen(true)
    },
    close: () => {
      setToken('')
      setIsOpen(false)
    },
  }
}
