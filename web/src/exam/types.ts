export type QuestionBlock = { type: string; text?: string; sourceId?: string; width?: number; height?: number }
export type Choice = { id: string; text: string; label?: string; blocks?: QuestionBlock[]; pictureOnly?: boolean }
export type Question = {
  id: string
  type: 'multiple_choice' | 'short_answer'
  // 'multiple' lets a student choose several options.
  selection?: 'single' | 'multiple'
  topic: string
  prompt: string
  context?: string
  choices?: Choice[]
  image?: string
  imageAlt?: string
  blocks?: QuestionBlock[]
}
export type ExamSettings = {
  durationMinutes: number
  backwardNavigation: boolean
  basicCalculator: boolean
  referenceSheet: boolean
}
export type Response = { value: string; flagged: boolean; eliminated: string[] }
export type Attempt = {
  id: string
  examVersionId: string
  settings: ExamSettings
  startedAt: number
  deadlineAt: number
  submittedAt?: number
  status: 'in_progress' | 'submitted'
  submissionReason?: 'manual' | 'timeout'
  currentIndex: number
  answers: Record<string, Response>
  secondsByQuestion: Record<string, number>
  enteredQuestionAt: number
  savedAt?: number
}
export type Snapshot = {
  attempt: Attempt
  responses: Record<string, Response>
  pendingCount: number
}
// Replace the adapter with HTTP calls when the Go attempt endpoints are ready.
export interface ExamApi {
  load(): Snapshot
  start(settings: ExamSettings): Snapshot
  updateResponse(questionId: string, patch: Partial<Response>): Snapshot
  navigate(index: number): Snapshot
  synchronize(): Promise<Snapshot>
  submit(): Promise<Snapshot>
}
