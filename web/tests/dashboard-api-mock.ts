import type { Page } from '@playwright/test'

import { defaultSettings, exam, questions, solutions } from '../src/exam/fixtures'
import type { PlayerQuestion, PlayerState } from '../src/exam/attemptApi'
import type { ExamDetail, ExamListItem } from '../src/library/dashboardApi'
import type { DraftQuestion } from '../src/library/importApi'

export const demoSummary: ExamListItem = {
  id: exam.backendId, title: exam.title, course: 'CS101', isDemo: true,
  questionCount: questions.length, durationMinutes: 60, activeAttempt: null, latestAttempt: null,
}
const demoDetail: ExamDetail = {
  ...demoSummary,
  description: null,
  questionTypes: ['multiple_choice', 'short_answer'],
  availableTools: { basicCalculator: true, referenceSheet: true },
  settings: defaultSettings,
  sourcePdf: { url: '/mock/cs101-practice-paper.pdf', filename: 'CS101_Practice_Assessment.pdf' },
  referenceSheetUrl: '/mock/cs101-reference.pdf',
}

const uploadId = '3b5ef974-795c-49b2-bb95-d4356ae9b665'
const upload = {
  id: uploadId, title: 'Uploaded practice paper', filename: 'cs101-reference.pdf', size: 5120, pageCount: 2,
  uploadedAt: new Date().toISOString(), course: '', status: 'converting', progress: 25,
  sourceUrl: '/mock/cs101-reference.pdf',
}
const draft = [{ id: 'draft-q1', type: 'short_answer', prompt: 'Original extracted prompt', modelAnswer: '', choices: null }]

// multipleSelect makes the first question "select all that apply" with these
// correct option ids.
export async function mockDashboardApi(page: Page, initialDraft: DraftQuestion[] = draft, multipleSelect?: string[]) {
  let settings = { ...defaultSettings }
  const attempts: PlayerState[] = []
  let imported: (typeof upload & { error?: string }) | null = null
  let published = false
  let edited = initialDraft
  const summary = (attempt: PlayerState) => ({
    id: attempt.id, startedAt: attempt.startedAt, submittedAt: attempt.submittedAt,
    deadlineAt: attempt.deadlineAt, status: attempt.status,
  })
  await page.route('**/api/exams', (route) => {
    const last = attempts.at(-1)
    return route.fulfill({ json: { exams: [{
      ...demoSummary, durationMinutes: settings.durationMinutes, latestAttempt: last ? summary(last) : null,
      activeAttempt: last?.status === 'in_progress' ? { ...summary(last), settings: last.settings } : null,
    }, ...(published ? [{ ...demoSummary, id: uploadId, title: upload.title, isDemo: false, questionCount: 1 }] : [])] } })
  })
  await page.route(`**/api/exams/${exam.backendId}`, (route) => {
    if (route.request().method() === 'DELETE') {
      return route.fulfill({ status: 404, json: { error: { message: 'This exam resource was not found.' } } })
    }
    return route.fulfill({ json: { ...demoDetail, settings } })
  })
  await page.route(`**/api/exams/${uploadId}`, (route) => {
    if (route.request().method() === 'DELETE') {
      imported = null
      published = false
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({ json: { ...demoDetail, id: uploadId, title: upload.title, isDemo: false, questionCount: 1 } })
  })
  await page.route(`**/api/me/exams/${exam.backendId}/settings`, (route) => {
    settings = route.request().postDataJSON()
    return route.fulfill({ json: { examId: exam.backendId, ...settings } })
  })
  await page.route(`**/api/exams/${exam.backendId}/attempts`, (route) => {
    if (route.request().method() === 'GET')
      return route.fulfill({ json: { examId: exam.backendId, attempts: attempts.map(summary).reverse() } })
    const now = new Date()
    const last = attempts.at(-1)
    if (last?.status === 'in_progress') return route.fulfill({ json: last })
    const attempt: PlayerState = {
      id: `00000000-0000-4000-8000-${String(attempts.length + 1).padStart(12, '0')}`,
      examId: exam.backendId, title: demoDetail.title, settings, serverTime: now.toISOString(),
      startedAt: now.toISOString(), deadlineAt: new Date(Number(now) + settings.durationMinutes * 60000).toISOString(),
      currentQuestionId: questions[0].id, currentQuestionEnteredAt: now.toISOString(),
      status: 'in_progress', submittedAt: null, referenceSheetUrl: demoDetail.referenceSheetUrl,
      questions: questions.map((question, index) => ({
        ...question, position: index + 1, ...(index === 0 && multipleSelect ? { selection: 'multiple' as const } : {}),
      })),
    }
    attempts.push(attempt)
    return route.fulfill({ status: 201, json: attempt })
  })
  await page.route('**/api/attempts/**', (route) => {
    const [, , , id, action, questionId] = new URL(route.request().url()).pathname.split('/')
    const attempt = attempts.find((item) => item.id === id)
    if (!attempt) return route.fulfill({ status: 404, json: { error: { message: 'Attempt not found.' } } })
    attempt.serverTime = new Date().toISOString()
    if (action === 'answers') {
      const question = attempt.questions.find((item) => item.id === questionId)!
      const { response, expectedRevision } = route.request().postDataJSON()
      if (expectedRevision !== (question.answer?.revision ?? 0)) return route.fulfill({ status: 409 })
      const saved = { questionId, savedAt: attempt.serverTime, revision: expectedRevision + 1 }
      question.answer = { ...response, ...saved, timeSpentSeconds: 0 }
      return route.fulfill({ json: saved })
    }
    if (action === 'navigation') attempt.currentQuestionId = route.request().postDataJSON().targetQuestionId
    if (action === 'submit') {
      attempt.status = 'submitted'
      attempt.submittedAt = attempt.serverTime
      attempt.submissionReason = 'manual'
      attempt.questions = attempt.questions.map((question): PlayerQuestion => {
        const solution = solutions[question.id]
        const correct = question.selection === 'multiple' && multipleSelect ? multipleSelect : solution.choice ? [solution.choice] : []
        return { ...question, solution: { correctChoiceIds: correct, explanation: solution.explanation } }
      })
    }
    return route.fulfill({ json: attempt })
  })
  await page.route('**/api/imports', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: imported ? [imported] : [] })
    const body = route.request().postData() ?? ''
    if (body.includes('invalid.pdf')) return route.fulfill({
      status: 400, json: { error: { message: 'Choose a readable PDF without password protection.' } },
    })
    imported = upload
    return route.fulfill({ status: 201, json: imported })
  })
  await page.route(`**/api/imports/${uploadId}/issues`, (route) => route.fulfill({ json: [] }))
  await page.route(`**/api/imports/${uploadId}/retry`, (route) => {
    imported = upload
    return route.fulfill({ json: imported })
  })
  await page.route(`**/api/imports/${uploadId}`, (route) => route.fulfill({ json: edited }))
  await page.route(`**/api/imports/${uploadId}/draft`, (route) => {
    edited = route.request().postDataJSON()
    return route.fulfill({ json: { saved: true } })
  })
  await page.route(`**/api/imports/${uploadId}/publish`, (route) => {
    published = true
    imported = null
    return route.fulfill({ json: { id: uploadId } })
  })
  return {
    finishImport: () => { imported = { ...upload, status: 'needs_review', progress: 100 } },
    failImport: () => { imported = { ...upload, status: 'failed', error: 'Conversion was interrupted.' } },
  }
}
