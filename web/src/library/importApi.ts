import { request } from './dashboardApi'
import type { Paper } from './types'
import type { QuestionBlock } from '../exam/types'

type ImportPaper = Pick<Paper, 'id' | 'title' | 'course' | 'filename' | 'size' | 'pageCount' | 'sourceUrl' | 'status' | 'error' | 'progress'> & {
  uploadedAt: string
}
export type DraftChoice = { id: string; label: string; text: string; correct: boolean; blocks?: QuestionBlock[] }
export type DraftQuestion = { id: string; type: string; prompt: string; modelAnswer: string; choices: DraftChoice[] | null; blocks?: QuestionBlock[]; number?: string; sourcePages?: number[]; selection?: 'multiple' | '' }
export type ImportIssue = {
  id: string
  page: number
  severity: 'critical' | 'warning' | 'info'
  reason: string
  resolved: boolean
}
export type RegionRepair = { questionId: string; prompt: string; choices: string[]; blocks?: QuestionBlock[]; regionComplete: boolean }

function paper(input: ImportPaper): Paper {
  return { ...input, uploadedAt: Date.parse(input.uploadedAt), demo: false, settings: {
    durationMinutes: 60, backwardNavigation: true, basicCalculator: false, referenceSheet: false,
  } }
}
export const importApi = {
  async list(signal: AbortSignal) {
    return (await request<ImportPaper[]>('/api/imports', 'Unable to load your imports.', { signal })).map(paper)
  },
  async upload(source: File, answerKey?: File, reference?: File) {
    const body = new FormData()
    body.append('question_paper', source)
    if (answerKey) body.append('answer_key', answerKey)
    if (reference) body.append('reference_sheet', reference)
    return paper(await request<ImportPaper>('/api/imports', 'Unable to upload the paper.', { method: 'POST', body }))
  },
  async retry(id: string) {
    return paper(await request<ImportPaper>(`/api/imports/${id}/retry`, 'Unable to retry conversion.', { method: 'POST' }))
  },
  async cancel(id: string) {
    return paper(await request<ImportPaper>('/api/imports/' + id + '/cancel', 'Unable to cancel conversion.', { method: 'POST' }))
  },
  draft(id: string, signal?: AbortSignal) {
    return request<DraftQuestion[]>(`/api/imports/${id}`, 'Unable to load the review draft.', { signal })
  },
  issues(id: string, signal?: AbortSignal) {
    return request<ImportIssue[]>('/api/imports/' + id + '/issues', 'Unable to load conversion issues.', { signal })
  },
  resolveRegion(id: string, issueId: string, repair: RegionRepair) {
    return request<{ id: string }>('/api/imports/' + id + '/issues/' + issueId + '/resolve', 'Unable to save the correction.', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(repair),
    })
  },
  save(id: string, questions: DraftQuestion[]) {
    return request<{ saved: boolean }>(`/api/imports/${id}/draft`, 'Unable to save the draft.', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(questions),
    })
  },
  publish(id: string) {
    return request<{ id: string }>(`/api/imports/${id}/publish`, 'Unable to publish the paper.', { method: 'POST' })
  },
}
