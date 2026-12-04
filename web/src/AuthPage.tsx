import { useState } from 'react'
import type { FormEvent } from 'react'

type Mode = 'login' | 'signup'

export default function AuthPage() {
  const [mode, setMode] = useState<Mode>('login')
  const [message, setMessage] = useState('')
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
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email, password }),
      })

      if (response.status === 404) {
        setMessage('The Go auth endpoint is not implemented yet.')
      } else if (!response.ok) {
        setMessage('The request failed. Please try again.')
      } else {
        form.reset()
        setMessage(isSignup ? 'Check your email for a verification code.' : 'Signed in.')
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
            required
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
    </section>
  )
}