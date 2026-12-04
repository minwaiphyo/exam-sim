import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import AuthPage from './AuthPage'
import { Brand } from './components/Brand'
import { ExamSessionPage } from './pages/ExamSessionPage'
import { DashboardPage } from './pages/DashboardPage'
import './style.css'

const root = document.getElementById('root')
if (!root) {
  throw new Error('Missing root element')
}

const page = window.location.pathname

createRoot(root).render(
  <StrictMode>
    {page === '/exam' ? (
      <ExamSessionPage />
    ) : page === '/auth' ? (
      <main className="auth-page">
        <Brand />
        <AuthPage />
        <a className="auth-dashboard-link" href="/">
          Back to paper dashboard
        </a>
      </main>
    ) : (
      <DashboardPage />
    )}
  </StrictMode>,
)
