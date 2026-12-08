import { request, type AttemptSummary } from '../library/dashboardApi'
import type { ExamSettings, Question, Response } from './types'

export type Solution = { correctChoiceIds: string[]; explanation?: string; modelAnswer?: string }
export type PlayerQuestion = Question & {
  position: number
  locked?: boolean
  answer?: Response & { revision: number; timeSpentSeconds: number; savedAt?: string }
  solution?: Solution
}
export type PlayerState = AttemptSummary & {
  examId: string
  title: string
  settings: ExamSettings
  serverTime: string
  currentQuestionId: string
  currentQuestionEnteredAt: string
  submissionReason?: 'manual' | 'timeout'
  referenceSheetUrl: string | null
  questions: PlayerQuestion[]
}

function post(method: 'POST' | 'PUT', body?: unknown): RequestInit {
  return body === undefined ? { method } : {
    method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  }
}

export const attemptApi = {
  async history(examId: string, signal: AbortSignal) {
    const { attempts } = await request<{ attempts: AttemptSummary[] }>(
      `/api/exams/${examId}/attempts`, 'Unable to load attempt history.', { signal },
    )
    return attempts
  },
  start(examId: string, key: string) {
    return request<PlayerState>(`/api/exams/${examId}/attempts`, 'Unable to start the attempt.', {
      method: 'POST', headers: { 'Idempotency-Key': key },
    })
  },
  get(id: string, signal?: AbortSignal) {
    return request<PlayerState>(`/api/attempts/${id}`, 'Unable to open the attempt.', { signal })
  },
  save(id: string, questionId: string, expectedRevision: number, response: Response) {
    return request<{ questionId: string; revision: number; savedAt: string }>(
      `/api/attempts/${id}/answers/${questionId}`, 'Unable to save the response.',
      post('PUT', { expectedRevision, response }),
    )
  },
  navigate(id: string, targetQuestionId: string) {
    return request<PlayerState>(`/api/attempts/${id}/navigation`, 'Unable to change questions.',
      post('POST', { targetQuestionId }),
    )
  },
  submit(id: string) {
    return request<PlayerState>(`/api/attempts/${id}/submit`, 'Unable to submit the attempt.', post('POST'))
  },
}

export function attemptURL(id: string) {
  return '/exam?attempt=' + encodeURIComponent(id)
}
