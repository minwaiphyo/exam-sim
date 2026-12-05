import { defaultSettings, exam, questions } from './fixtures'
import type {
  Attempt,
  ExamApi,
  ExamSettings,
  Response,
  Snapshot,
} from './types'

export function attemptStorageKey() {
  const email = sessionStorage.getItem('examsim.account')
  if (!email) throw new Error('Sign in before opening an attempt.')
  return `examsim.mock.v1:${encodeURIComponent(email)}`
}
type PendingResponse = { response: Response; revision: number }
type RecordState = {
  attempt: Attempt
  pending: Record<string, PendingResponse>
  revision: number
  committedRevisions?: Record<string, number>
}
const emptyResponse = (): Response => ({
  value: '',
  flagged: false,
  eliminated: [],
})
function write(record: RecordState) {
  // Device write failures propagate: never claim a response was saved if storage failed.
  localStorage.setItem(attemptStorageKey(), JSON.stringify(record))
}
function create(settings: ExamSettings): RecordState {
  const now = Date.now()
  return {
    attempt: {
      id: crypto.randomUUID(),
      examVersionId: exam.versionId,
      settings: { ...settings },
      startedAt: now,
      deadlineAt: now + settings.durationMinutes * 60_000,
      status: 'in_progress',
      currentIndex: 0,
      answers: {},
      secondsByQuestion: {},
      enteredQuestionAt: now,
    },
    pending: {},
    revision: 0,
  }
}
function recordTime(attempt: Attempt, until = Date.now()) {
  if (attempt.status === 'submitted') return
  const id = questions[attempt.currentIndex].id
  const end = Math.min(until, attempt.deadlineAt)
  attempt.secondsByQuestion[id] =
    (attempt.secondsByQuestion[id] ?? 0) +
    Math.max(0, end - attempt.enteredQuestionAt) / 1000
  attempt.enteredQuestionAt = end
}
function read(): RecordState {
  const stored = localStorage.getItem(attemptStorageKey())
  const record: RecordState = stored
    ? JSON.parse(stored)
    : create(defaultSettings)
  if (record.attempt.examVersionId !== exam.versionId)
    throw new Error(
      'This demo uses an unsupported exam version. Clear this site’s storage to restart.',
    )
  if (
    record.attempt.status === 'in_progress' &&
    Date.now() >= record.attempt.deadlineAt
  ) {
    recordTime(record.attempt, record.attempt.deadlineAt)
    record.attempt.status = 'submitted'
    record.attempt.submittedAt = record.attempt.deadlineAt
    record.attempt.submissionReason = 'timeout'
    record.pending = {} // Late device-only responses must not become committed answers.
    write(record)
  } else if (!stored) write(record)
  return record
}
function snapshot(record: RecordState): Snapshot {
  return {
    attempt: record.attempt,
    responses: {
      ...record.attempt.answers,
      ...Object.fromEntries(
        Object.entries(record.pending).map(([id, pending]) => [
          id,
          pending.response,
        ]),
      ),
    },
    pendingCount: Object.keys(record.pending).length,
  }
}
export const mockExamApi: ExamApi = {
  load: () => snapshot(read()),
  start(settings) {
    const record = create(settings)
    write(record)
    return snapshot(record)
  },
  updateResponse(questionId, patch) {
    const record = read()
    if (record.attempt.status !== 'in_progress') return snapshot(record)
    if (questionId !== questions[record.attempt.currentIndex].id)
      throw new Error('This question is no longer editable.')
    const response =
      record.pending[questionId]?.response ??
      record.attempt.answers[questionId] ??
      emptyResponse()
    record.pending[questionId] = {
      response: { ...response, ...patch },
      revision: ++record.revision,
    }
    write(record)
    return snapshot(record)
  },
  navigate(index) {
    const record = read()
    if (index < 0 || index >= questions.length) return snapshot(record)
    if (
      record.attempt.status === 'in_progress' &&
      !record.attempt.settings.backwardNavigation
    ) {
      if (index !== record.attempt.currentIndex + 1)
        throw new Error(
          'This attempt only permits moving to the next question.',
        )
      if (!navigator.onLine || Object.keys(record.pending).length)
        throw new Error(
          'Wait for your responses to sync before moving forward.',
        )
    }
    recordTime(record.attempt)
    record.attempt.currentIndex = index
    record.attempt.enteredQuestionAt = Date.now()
    write(record)
    return snapshot(record)
  },
  async synchronize() {
    const captured = read()
    if (
      !navigator.onLine ||
      captured.attempt.status !== 'in_progress' ||
      !Object.keys(captured.pending).length
    )
      return snapshot(captured)
    await new Promise((resolve) => setTimeout(resolve, 350))
    const record = read()
    if (
      !navigator.onLine ||
      record.attempt.status !== 'in_progress' ||
      record.attempt.id !== captured.attempt.id
    )
      return snapshot(record)
    record.committedRevisions ??= {}
    for (const [id, pending] of Object.entries(captured.pending)) {
      if ((record.committedRevisions[id] ?? 0) >= pending.revision) continue
      record.attempt.answers[id] = pending.response
      record.committedRevisions[id] = pending.revision
      if (record.pending[id]?.revision === pending.revision)
        delete record.pending[id]
    }
    record.attempt.savedAt = Date.now()
    write(record)
    return snapshot(record)
  },
  async submit() {
    await this.synchronize()
    const record = read()
    if (record.attempt.status === 'submitted') return snapshot(record)
    if (!navigator.onLine)
      throw new Error(
        'Reconnect before submitting. Pending responses remain on this device.',
      )
    if (Object.keys(record.pending).length)
      throw new Error('Responses are still saving. Please try again.')
    recordTime(record.attempt)
    record.attempt.status = 'submitted'
    record.attempt.submissionReason = 'manual'
    record.attempt.submittedAt = Date.now()
    write(record)
    return snapshot(record)
  },
}
