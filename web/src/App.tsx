import { useEffect, useRef, useState } from 'react'
import AuthPage from './AuthPage'
import { Brand } from './components/Brand'
import { DashboardPage } from './pages/DashboardPage'
import { ExamSessionPage } from './pages/ExamSessionPage'

export default function App() {
  const path = window.location.pathname
  const [email, setEmail] = useState('')
  const [checking, setChecking] = useState(true)
  const [error, setError] = useState('')
  const currentEmail = useRef('')

  useEffect(() => {
    if (path === '/auth') return
    let active = true
    let requestInProgress = false
    const controller = new AbortController()

    async function checkSession() {
      if (requestInProgress) return
      requestInProgress = true
      try {
        const response = await fetch('/api/me', {
          credentials: 'same-origin',
          cache: 'no-store',
          signal: controller.signal,
        })
        if (!active) return
        if (response.status === 401) {
          // No storage is cleared: pending answers survive signing back in.
          const next = path === '/exam' ? path + window.location.search : '/'
          const expired = currentEmail.current ? '&expired=1' : ''
          window.location.replace(
            `/auth?next=${encodeURIComponent(next)}${expired}`,
          )
          return
        }
        if (!response.ok)
          throw new Error(
            'Could not check your session. Make sure the Go API and PostgreSQL are running.',
          )
        const user: { email: string } = await response.json()
        if (!user.email)
          throw new Error('The server did not return an account.')
        if (!active) return
        // A different account in another tab must not reuse the old account's mock data.
        if (currentEmail.current && currentEmail.current !== user.email) {
          window.location.reload()
          return
        }
        sessionStorage.setItem('examsim.account', user.email)
        currentEmail.current = user.email
        setEmail(user.email)
        setError('')
      } catch (cause) {
        if (active)
          setError(
            cause instanceof Error
              ? cause.message
              : 'Could not connect to the API.',
          )
      } finally {
        requestInProgress = false
        if (active) setChecking(false)
      }
    }

    void checkSession()
    const recheck = () => {
      if (document.visibilityState === 'visible') void checkSession()
    }
    const interval = setInterval(recheck, 60_000)
    window.addEventListener('focus', recheck)
    window.addEventListener('online', recheck)
    document.addEventListener('visibilitychange', recheck)
    return () => {
      active = false
      controller.abort()
      clearInterval(interval)
      window.removeEventListener('focus', recheck)
      window.removeEventListener('online', recheck)
      document.removeEventListener('visibilitychange', recheck)
    }
  }, [path])

  if (path === '/auth')
    return (
      <main className="auth-page">
        <Brand />
        <AuthPage />
      </main>
    )
  if (checking)
    return (
      <main className="loading-screen">
        <Brand />
        <p role="status">Checking your session…</p>
      </main>
    )
  if (!email)
    return (
      <main className="auth-page">
        <Brand />
        <p role="alert" className="auth-error">
          {error}
        </p>
        <button
          className="button primary"
          onClick={() => window.location.reload()}
        >
          Try again
        </button>
        <p>
          <a className="auth-dashboard-link" href="/auth">
            Go to sign in
          </a>
        </p>
      </main>
    )

  return (
    <>
      {error && (
        <div className="session-notice" role="alert">
          Your session could not be checked. You can keep working on this
          device; reconnect to check again.
        </div>
      )}
      {path === '/exam' ? <ExamSessionPage /> : <DashboardPage email={email} />}
    </>
  )
}
