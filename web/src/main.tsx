import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { ExamSessionPage } from './pages/ExamSessionPage'
import { DashboardPage } from './pages/DashboardPage'
import './style.css'

const root = document.getElementById('root')
if (!root) {
  throw new Error('Missing root element')
}

createRoot(root).render(
  <StrictMode>
    {window.location.pathname === '/exam' ? (
      <ExamSessionPage />
    ) : (
      <DashboardPage />
    )}
  </StrictMode>,
)
