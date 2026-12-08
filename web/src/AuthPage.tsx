import { useState } from 'react'
import type { FormEvent } from 'react'

type Mode = 'login' | 'signup'

export default function AuthPage() {
  const [mode, setMode] = useState<Mode>('login')
  const parameters = new URLSearchParams(window.location.search)
  const requested = parameters.get('next') ?? ''
  const next = /^\/exam(?:\?attempt=[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})?$/i.test(requested) ? requested : '/'
  const [message, setMessage] = useState(
    parameters.has('expired')
      ? 'Your session expired. Sign in again to continue. Your saved responses stay on this device and your exam timer keeps running.'
      : '',
  )
  const [submitting, setSubmitting] = useState(false)

  const isSignup = mode === 'signup'
  const title = isSignup ? 'Create account' : 'Sign in'

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const form = event.currentTarget
    const fields = new FormData(form)
    const email = String(fields.get('email') ?? '').trim()
    const password = String(fields.get('password') ?? '')

    setSubmitting(true)
    setMessage('')

    try {
      const response = await fetch(`/api/auth/${mode}`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email, password }),
      })

      if (response.status === 404) {
        setMessage(
          'Local sign-in is unavailable. Start the Go API with local authentication enabled.',
        )
      } else if (!response.ok) {
        setMessage(
          (await response.text()).trim() ||
            'The request failed. Please try again.',
        )
      } else {
        form.reset()
        if (isSignup) {
          setMode('login')
          setMessage('Account created. Sign in to continue.')
        } else {
          window.location.assign(next)
        }
      }
    } catch {
      setMessage('Could not connect to the server.')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <section className="auth" aria-labelledby="auth-title">
      <h2 id="auth-title">{title}</h2>

      <form key={mode} onSubmit={handleSubmit}>
        <label>
          Email
          <input name="email" type="email" autoComplete="username" required />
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

        <button type="submit" disabled={submitting}>
          {submitting ? 'Submitting…' : title}
        </button>
      </form>

      <p role="status">{message}</p>

      <button
        type="button"
        disabled={submitting}
        onClick={() => {
          setMode(isSignup ? 'login' : 'signup')
          setMessage('')
        }}
      >
        {isSignup ? 'Back to sign in' : 'Create an account'}
      </button>
      <p>
        <a className="auth-dashboard-link" href="/">
          Back to paper dashboard
        </a>
      </p>
    </section>
  )
}
