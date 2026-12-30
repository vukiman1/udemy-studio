import { ChevronRight, UserRound } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { useJobs, useLoginStatus, usePastedLogins } from '../../api/download-queries'
import { LoginNeed, loginNeed, usableLogins } from './login-source'
import { PastedLogins } from './pasted-logins/PastedLogins'
import { ProfilePicker } from './ProfilePicker'

const NEED_LABELS: Readonly<Record<LoginNeed, string>> = {
  [LoginNeed.Missing]: 'No login',
  [LoginNeed.Rejected]: 'Login expired',
}

// UdemyAccount stays folded until a login is needed, since one lasts for weeks.
export function UdemyAccount(): ReactElement {
  const logins = usePastedLogins()
  const status = useLoginStatus()
  const jobs = useJobs()
  const [chosen, setChosen] = useState<boolean>()
  const isKnown = logins.data !== undefined && !status.isPending
  const need = isKnown ? loginNeed(logins.data, status.data, jobs.data?.[0]) : undefined
  const count = isKnown ? usableLogins(logins.data, status.data) : 0
  const isOpen = chosen ?? (need !== undefined || logins.isError)

  return (
    <section className="rounded-[20px] bg-card" aria-labelledby="udemy-account-title">
      <details className="group" open={isOpen}>
        <summary
          className="flex cursor-pointer list-none items-center gap-2 px-6 py-5 [&::-webkit-details-marker]:hidden"
          onClick={(event) => {
            event.preventDefault()
            setChosen(!isOpen)
          }}
        >
          <UserRound className="size-[18px] text-muted" aria-hidden="true" />
          <h2 id="udemy-account-title" className="flex-1 text-base font-semibold">
            Udemy account
          </h2>
          {need !== undefined ? (
            <span className="text-[13px] text-danger">{NEED_LABELS[need]}</span>
          ) : (
            isKnown && (
              <span className="text-[13px] text-muted">
                {count} {count === 1 ? 'login' : 'logins'}
              </span>
            )
          )}
          <ChevronRight
            className="size-4 text-muted transition-transform group-open:rotate-90"
            aria-hidden="true"
          />
        </summary>
        <div className="grid gap-4 px-6 pb-6">
          <ProfilePicker />
          <PastedLogins />
        </div>
      </details>
    </section>
  )
}
