import type { ExamSettings } from '../exam/types'

export type AttemptSummary = {
  id: string
  status: 'in_progress' | 'submitted'
  startedAt: string
  deadlineAt: string
  submittedAt: string | null
}

export type ExamListItem = {
  id: string
  title: string
  course: string | null
  isDemo: boolean
  questionCount: number
  durationMinutes: number
  activeAttempt: (AttemptSummary & { settings: ExamSettings }) | null
  latestAttempt: AttemptSummary | null
}

export type ExamDetail = Pick<
  ExamListItem,
  'id' | 'title' | 'course' | 'isDemo' | 'questionCount'
> & {
  description: string | null
  questionTypes: Array<'multiple_choice' | 'short_answer'>
  availableTools: Pick<ExamSettings, 'basicCalculator' | 'referenceSheet'>
  settings: ExamSettings
  sourcePdf: { url: string; filename: string } | null
  referenceSheetUrl: string | null
}

export class ApiError extends Error {
  constructor(message: string, public readonly code?: string) {
    super(message)
    this.name = 'ApiError'
  }
}

async function requestResponse(path: string, fallback: string, options?: RequestInit) {
  const response = await fetch(path, { credentials: 'same-origin', cache: 'no-store', ...options })
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new ApiError(body?.error?.message || fallback, body?.error?.code)
  }
  return response
}

export async function request<T>(path: string, fallback: string, options?: RequestInit): Promise<T> {
  return (await requestResponse(path, fallback, options)).json()
}

export const dashboardApi = {
  async remove(id: string) {
    await requestResponse(`/api/exams/${encodeURIComponent(id)}`, 'The paper could not be deleted.', { method: 'DELETE' })
  },

  async list(signal: AbortSignal) {
    const { exams } = await request<{ exams: ExamListItem[] }>(
      '/api/exams', 'Your exams could not be loaded.', { signal },
    )
    return exams
  },

  get(id: string, signal: AbortSignal) {
    return request<ExamDetail>(
      `/api/exams/${encodeURIComponent(id)}`, 'This exam could not be loaded.', { signal },
    )
  },

  saveSettings(id: string, settings: ExamSettings) {
    return request<ExamSettings & { examId: string }>(
      `/api/me/exams/${encodeURIComponent(id)}/settings`,
      'Settings could not be saved. Please try again.',
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(settings),
      },
    )
  },
}
