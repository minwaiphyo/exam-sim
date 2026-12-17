import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'

type Mode = 'login' | 'signup' | 'forgot'
type Credentials = { email: string; password: string }

function authRequest(path: string, body: (Credentials & { code?: string }) | { email: string } | { token: string; password: string }) {
  return fetch(`/api/auth/${path}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

async function authErrorMessage(response: Response) {
  if (response.status === 429) {
    const seconds = Number(response.headers.get('Retry-After'))
    if (Number.isFinite(seconds) && seconds > 0) {
      const duration = seconds >= 60
        ? new Intl.NumberFormat('en', { style: 'unit', unit: 'minute' }).format(Math.ceil(seconds / 60))
        : new Intl.NumberFormat('en', { style: 'unit', unit: 'second' }).format(seconds)
      return 'Too many attempts. Try again in ' + duration + '.'
    }
  }
  return (await response.text()).trim() || 'The request failed. Please try again.'
}

export default function AuthPage() {
  const [mode, setMode] = useState<Mode>('login')
  const [pending, setPending] = useState<Credentials | null>(null)
  const [resetToken, setResetToken] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('reset'))
  const [emailHint, setEmailHint] = useState('')
  const parameters = new URLSearchParams(window.location.search)
  const requested = parameters.get('next') ?? ''
  const next = /^\/exam(?:\?attempt=[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})?$/i.test(requested) ? requested : '/'
  const [message, setMessage] = useState(
    parameters.has('expired')
      ? 'Your session expired. Sign in again to continue. Your saved responses stay on this device and your exam timer keeps running.'
      : '',
  )
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    function clearResetFragment() {
      window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search)
    }

    function openResetLink() {
      const token = new URLSearchParams(window.location.hash.slice(1)).get('reset')
      if (token === null) return
      clearResetFragment()
      setPending(null)
      setMode('login')
      setMessage('')
      setResetToken(token)
    }

    if (new URLSearchParams(window.location.hash.slice(1)).has('reset')) clearResetFragment()
    window.addEventListener('hashchange', openResetLink)
    return () => window.removeEventListener('hashchange', openResetLink)
  }, [])

  const isSignup = mode === 'signup'
  const title = resetToken !== null ? 'Reset password'
    : pending ? 'Verify your email'
    : mode === 'forgot' ? 'Forgot password'
    : isSignup ? 'Create account' : 'Sign in'

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const credentials = {
      email: String(fields.get('email') ?? '').trim(),
      password: String(fields.get('password') ?? ''),
    }

    setSubmitting(true)
    setMessage('')
    try {
      const response = await authRequest(mode, credentials)
      if (response.status === 404) {
        setMessage('Local sign-in is unavailable. Start the Go API with local authentication enabled.')
      } else if (isSignup && (response.ok || response.status === 502)) {
        setPending(credentials)
        setMessage(response.ok
          ? 'We sent a six-digit verification code.'
          : (await response.text()).trim())
      } else if (!isSignup && response.status === 403) {
        const body = await response.json().catch(() => null)
        if (body?.error?.code === 'email_unverified') {
          setPending(credentials)
          setMessage('Enter your verification code or request a new one.')
        } else {
          setMessage('Sign-in was denied.')
        }
      } else if (!response.ok) {
        setMessage(await authErrorMessage(response))
      } else {
        window.location.assign(next)
      }
    } catch {
      setMessage('Could not connect to the server.')
    } finally {
      setSubmitting(false)
    }
  }

  async function requestVerification(code?: string) {
    if (!pending || submitting) return
    setSubmitting(true)
    setMessage('')
    try {
      const response = await authRequest(
        code === undefined ? 'resend-verification' : 'verify-email',
        { ...pending, code },
      )
      if (!response.ok) {
        setMessage(await authErrorMessage(response))
        return
      }
      if (code === undefined) {
        setMessage('We sent a new verification code.')
        return
      }
      setEmailHint(pending.email)
      setPending(null)
      setMode('login')
      setMessage('Email verified. Sign in to continue.')
    } catch {
      setMessage('Could not connect to the server.')
    } finally {
      setSubmitting(false)
    }
  }

  async function requestPasswordRecovery(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const password = String(fields.get('password') ?? '')
    const email = String(fields.get('email') ?? '').trim()
    if (resetToken !== null && password !== fields.get('confirmPassword')) {
      setMessage('The passwords do not match.')
      return
    }

    setSubmitting(true)
    setMessage('')
    try {
      const response = resetToken === null
        ? await authRequest('forgot-password', { email })
        : await authRequest('reset-password', { token: resetToken, password })
      if (!response.ok) {
        setMessage(await authErrorMessage(response))
        return
      }
      if (resetToken === null) {
        setEmailHint(email)
        setMessage('If an account exists for that email, we’ll send a reset link.')
        return
      }
      setResetToken(null)
      setMode('login')
      setMessage('Password reset. Sign in with your new password.')
    } catch {
      setMessage('Could not connect to the server.')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <section className="auth" aria-labelledby="auth-title">
      <h2 id="auth-title">{title}</h2>
      {resetToken !== null || mode === 'forgot' ? (
        <form key={title} onSubmit={requestPasswordRecovery}>
          {resetToken !== null ? (
            <>
              <label>
                New password
                <input name="password" type="password" autoComplete="new-password" minLength={12} required disabled={submitting} />
              </label>
              <label>
                Confirm new password
                <input name="confirmPassword" type="password" autoComplete="new-password" minLength={12} required disabled={submitting} />
              </label>
            </>
          ) : (
            <label>
              Email
              <input name="email" type="email" autoComplete="email" defaultValue={emailHint} required disabled={submitting} />
            </label>
          )}
          <button type="submit" disabled={submitting}>
            {resetToken !== null ? 'Set new password' : 'Send reset link'}
          </button>
        </form>
      ) : pending ? (
        <form onSubmit={(event) => {
          event.preventDefault()
          void requestVerification(String(new FormData(event.currentTarget).get('code') ?? ''))
        }}>
          <p>Enter the code sent to <strong>{pending.email}</strong>.</p>
          <label>
            Verification code
            <input name="code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required disabled={submitting} />
          </label>
          <button type="submit" disabled={submitting}>Verify email</button>
          <button type="button" disabled={submitting} onClick={() => void requestVerification()}>Resend code</button>
        </form>
      ) : (
        <form key={mode} onSubmit={handleSubmit}>
          <label>
            Email
            <input name="email" type="email" autoComplete="username" defaultValue={emailHint} required disabled={submitting} />
          </label>
          <label>
            Password
            <input
              name="password"
              type="password"
              autoComplete={isSignup ? 'new-password' : 'current-password'}
              minLength={isSignup ? 12 : undefined}
              required
              disabled={submitting}
            />
          </label>
          <button type="submit" disabled={submitting}>{submitting ? 'Submitting…' : title}</button>
        </form>
      )}
      <p role="status">{message}</p>
      <div className="auth-actions">
        {mode === 'login' && !pending && resetToken === null && (
          <button type="button" disabled={submitting} onClick={() => {
            setMode('forgot')
            setMessage('')
          }}>Forgot password?</button>
        )}
        <button
          type="button"
          disabled={submitting}
          onClick={() => {
            if (pending) setEmailHint(pending.email)
            setPending(null)
            setResetToken(null)
            setMode(mode === 'login' && !pending && resetToken === null ? 'signup' : 'login')
            setMessage('')
          }}
        >
          {mode === 'login' && !pending && resetToken === null ? 'Create an account' : 'Back to sign in'}
        </button>
      </div>
      <p>
        <a className="auth-dashboard-link" href="/">
          Back to paper dashboard
        </a>
      </p>
    </section>
  )
}
