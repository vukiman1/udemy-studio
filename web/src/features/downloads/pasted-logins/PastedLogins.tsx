import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { KeyRound, Plus } from 'lucide-react'
import {
  checkPastedLogin,
  forgetPastedLogin,
  savePastedLogin,
  usePastedLogins,
} from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { InlineCode } from '../../../ui/InlineCode'
import { SavedTokenRow } from './SavedTokenRow'
import { TokenForm } from './TokenForm'
import { useTokenForm } from './use-token-form'

// A token pasted by hand stands in for Chrome where the app cannot read it, such as in Docker.
export function PastedLogins(): ReactElement {
  const queryClient = useQueryClient()
  const logins = usePastedLogins()
  const form = useTokenForm()
  const [liveByHost, setLiveByHost] = useState<Readonly<Record<string, boolean>>>({})
  const hasLogins = logins.data !== undefined && logins.data.length > 0
  const isFormShown = form.isOpen || (logins.data !== undefined && !hasLogins)
  const canSave = form.host.trim() !== '' && form.token.trim() !== ''

  const refresh = (): Promise<void> =>
    queryClient.invalidateQueries({ queryKey: QUERY_KEYS.pastedLogins })
  const save = useMutation({
    mutationFn: () => savePastedLogin(form.host, form.token),
    onSuccess: async () => {
      form.close()
      await refresh()
    },
  })
  const check = useMutation({
    mutationFn: async (host: string) => ({ host, isLive: await checkPastedLogin(host) }),
    onSuccess: ({ host, isLive }) => {
      setLiveByHost((current) => ({ ...current, [host]: isLive }))
    },
  })
  const forget = useMutation({ mutationFn: forgetPastedLogin, onSuccess: refresh })
  const errors = [logins.error, save.error, check.error, forget.error].filter(
    (error): error is Error => error !== null,
  )

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <KeyRound className="size-4 text-muted" aria-hidden="true" />
          <h3 className="text-sm font-semibold">Pasted tokens</h3>
        </div>
        {hasLogins && !isFormShown && (
          <Button
            variant={ButtonVariant.Secondary}
            size={ButtonSize.Small}
            icon={Plus}
            onClick={() => {
              form.open('')
            }}
          >
            Add token
          </Button>
        )}
      </div>

      {hasLogins && (
        <ul className="grid list-none gap-2">
          {logins.data.map((saved) => (
            <SavedTokenRow
              key={saved.host}
              saved={saved}
              isLive={liveByHost[saved.host]}
              isChecking={check.isPending && check.variables === saved.host}
              isCheckDisabled={check.isPending}
              isDeleting={forget.isPending && forget.variables === saved.host}
              isDeleteDisabled={forget.isPending}
              onCheck={() => {
                check.mutate(saved.host)
              }}
              onReplace={() => {
                form.open(saved.host)
              }}
              onDelete={() => {
                forget.mutate(saved.host)
              }}
            />
          ))}
        </ul>
      )}

      {isFormShown && (
        <TokenForm
          host={form.host}
          token={form.token}
          isHostLocked={form.isHostLocked}
          isCancelable={hasLogins}
          isSaving={save.isPending}
          canSave={canSave && !save.isPending}
          hostInputRef={form.hostInputRef}
          tokenInputRef={form.tokenInputRef}
          onHostChange={form.setHost}
          onTokenChange={form.setToken}
          onSubmit={() => {
            save.mutate()
          }}
          onCancel={form.close}
        />
      )}

      {errors.map((error) => (
        <p key={error.message} className="text-[13px] text-danger" role="alert">
          {error.message}
        </p>
      ))}

      <p className="text-xs leading-relaxed text-muted">
        In Chrome on Udemy: <InlineCode>F12</InlineCode> → Application → Cookies → copy{' '}
        <InlineCode>access_token</InlineCode>. Lasts about 30 days.
      </p>
    </div>
  )
}
