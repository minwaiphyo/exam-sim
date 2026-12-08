import type { ExamSettings } from '../exam/types'

export type PaperStatus = 'ready' | 'converting' | 'needs_review' | 'failed'
export type Paper = {
  id: string
  title: string
  course: string
  filename: string
  size: number
  uploadedAt: number
  status: PaperStatus
  conversionStartedAt?: number
  progress?: number
  questionCount?: number
  pageCount?: number
  settings: ExamSettings
  demo: boolean
  sourceUrl?: string
  file?: Blob
  error?: string
}

export const CONVERSION_MS = 12000
export function fileSizeLabel(bytes: number) {
  return bytes < 1024 * 1024
    ? `${Math.max(1, Math.round(bytes / 1024))} KB`
    : `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
export function paperStatus(paper: Paper, now: number): PaperStatus {
  return paper.status === 'converting' &&
    paper.conversionStartedAt &&
    now - paper.conversionStartedAt >= CONVERSION_MS
    ? 'needs_review'
    : paper.status
}
export function conversionProgress(paper: Paper, now: number) {
  if (paper.progress !== undefined) return paper.progress
  return Math.min(
    100,
    Math.max(
      4,
      Math.round(
        ((now - (paper.conversionStartedAt ?? now)) / CONVERSION_MS) * 100,
      ),
    ),
  )
}
export const statusLabels: Record<PaperStatus, string> = {
  ready: 'Ready to practise',
  converting: 'Converting',
  needs_review: 'Needs review',
  failed: 'Conversion failed',
}
