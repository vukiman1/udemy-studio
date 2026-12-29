import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, LogIn, LogOut } from 'lucide-react'
import type { ReactElement } from 'react'
import {
  cancelGoogleSignIn,
  signOutOfGoogle,
  startGoogleSignIn,
  useGoogleAccount,
  useGoogleUsage,
} from '../../api/google-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { GoogleAccount } from '../../api/types'
import { formatGigabytes } from '../../app/format-gigabytes'
import { StorageUsageMeter } from '../../app/StorageUsageMeter'
import { Button, ButtonVariant } from '../../ui/Button'
import { SettingsCard } from '../../ui/SettingsCard'
import { SETTINGS_LABEL, SETTINGS_ROW } from '../../ui/settings-row'
import { LearningBackupField } from './LearningBackupField'

const CARD_TITLE = 'Google Drive'
const BACKUP_LABEL = 'Progress & notes'

export function GoogleDriveCard(): ReactElement {
  const account = useGoogleAccount()

  return (
    <SettingsCard title={CARD_TITLE}>
      <div className={SETTINGS_ROW}>
        <span className={SETTINGS_LABEL}>{CARD_TITLE}</span>
        <div className="grid justify-items-start gap-3">
          {account.data !== undefined && <AccountPanel account={account.data} />}
          {account.data === undefined && account.isError && (
            <ErrorText message={account.error.message} />
          )}
        </div>
      </div>
      {account.data?.state === 'signed_in' && (
        <div className={SETTINGS_ROW}>
          <span className={SETTINGS_LABEL}>{BACKUP_LABEL}</span>
          <LearningBackupField />
        </div>
      )}
    </SettingsCard>
  )
}

interface AccountPanelProps {
  readonly account: GoogleAccount
}

function AccountPanel({ account }: AccountPanelProps): ReactElement {
  switch (account.state) {
    case 'unavailable':
      return <p className="text-[13px] text-muted">Not set up on this server</p>
    case 'signed_out':
      return <SignInField label="Sign in with Google" failure={account.failure} />
    case 'waiting':
      return <ApprovalField account={account} />
    case 'signed_in':
      return <SignedInField email={account.email} />
    case 'expired':
      return (
        <>
          <AccountEmail email={account.email} />
          <p className="text-[13px] text-muted">Signed out by Google</p>
          <SignInField label="Sign in again" failure={account.failure} />
          <SignOutButton />
        </>
      )
  }
}

interface SignInFieldProps {
  readonly label: string
  readonly failure: string | undefined
}

function SignInField({ label, failure }: SignInFieldProps): ReactElement {
  const queryClient = useQueryClient()
  const start = useMutation({
    mutationFn: startGoogleSignIn,
    onSuccess: (account) => {
      queryClient.setQueryData(QUERY_KEYS.googleAccount, account)
    },
    onError: () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.googleAccount }),
  })
  const message = start.error?.message ?? failure

  return (
    <>
      <Button
        variant={ButtonVariant.Primary}
        icon={LogIn}
        isLoading={start.isPending}
        disabled={start.isPending}
        onClick={() => {
          start.mutate()
        }}
      >
        {label}
      </Button>
      {message !== undefined && <ErrorText message={message} />}
    </>
  )
}

function ApprovalField({ account }: AccountPanelProps): ReactElement {
  const queryClient = useQueryClient()
  const cancel = useMutation({
    mutationFn: cancelGoogleSignIn,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.googleAccount }),
  })

  return (
    <>
      <span className="font-mono text-[28px] font-semibold tracking-wider select-all">
        {account.userCode}
      </span>
      <div className="flex flex-wrap gap-2.5">
        <Button
          variant={ButtonVariant.Primary}
          icon={ExternalLink}
          to={account.verificationUrl ?? ''}
          target="_blank"
          rel="noreferrer"
        >
          Open Google
        </Button>
        <Button
          disabled={cancel.isPending}
          onClick={() => {
            cancel.mutate()
          }}
        >
          Cancel
        </Button>
      </div>
      {cancel.isError && <ErrorText message={cancel.error.message} />}
    </>
  )
}

interface AccountEmailProps {
  readonly email: string | undefined
}

function SignedInField({ email }: AccountEmailProps): ReactElement {
  return (
    <>
      <AccountEmail email={email} />
      <DriveUsage />
      <SignOutButton />
    </>
  )
}

function SignOutButton(): ReactElement {
  const queryClient = useQueryClient()
  const signOut = useMutation({
    mutationFn: signOutOfGoogle,
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: QUERY_KEYS.googleUsage })
      queryClient.removeQueries({ queryKey: QUERY_KEYS.learningBackupStatus })
      queryClient.removeQueries({ queryKey: QUERY_KEYS.learningBackups })
      return queryClient.invalidateQueries({ queryKey: QUERY_KEYS.googleAccount })
    },
  })

  return (
    <>
      <Button
        icon={LogOut}
        disabled={signOut.isPending}
        onClick={() => {
          signOut.mutate()
        }}
      >
        Sign out
      </Button>
      {signOut.isError && <ErrorText message={signOut.error.message} />}
    </>
  )
}

function AccountEmail({ email }: AccountEmailProps): ReactElement | null {
  if (email === undefined) return null
  return <span className="text-[15px]">{email}</span>
}

function DriveUsage(): ReactElement | null {
  const usage = useGoogleUsage()
  if (usage.isError) return <ErrorText message={usage.error.message} />
  if (usage.data == null) return null
  const { usedBytes, quotaBytes } = usage.data
  if (quotaBytes === undefined)
    return <span className="tabular-nums">{`${formatGigabytes(usedBytes)} GB`}</span>
  return <StorageUsageMeter usedBytes={usedBytes} quotaBytes={quotaBytes} />
}

interface ErrorTextProps {
  readonly message: string
}

function ErrorText({ message }: ErrorTextProps): ReactElement {
  return (
    <p className="text-[13px] text-danger" role="alert">
      {message}
    </p>
  )
}
