import { StrictMode, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import AuthPage from './AuthPage'
import './style.css'

function App() {
  const [status, setStatus] = useState('Checking API…')

  useEffect(() => {
    const controller = new AbortController()

    async function checkHealth() {
      try {
        const response = await fetch('/api/health', { signal: controller.signal })
        if (!response.ok) {
          throw new Error('Health check failed')
        }

        const result = await response.json()
        setStatus(result.status === 'ok' ? 'API connected' : 'API unavailable')
      } catch {
        if (!controller.signal.aborted) {
          setStatus('API unavailable')
        }
      }
    }

    void checkHealth()
    return () => controller.abort()
  }, [])

  return (
    <main>
      <h1>ExamSim</h1>
      <p role="status">{status}</p>
      <AuthPage />
    </main>
  )
}

const root = document.getElementById('root')
if (!root) {
  throw new Error('Missing root element')
}

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
