import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../library/dashboardApi'
import { attemptApi, attemptURL, type PlayerState } from './attemptApi'
import type { Response, Snapshot } from './types'

type Pending = Record<string, { response: Response; revision: number }>
const empty: Response = { value: '', flagged: false, eliminated: [] }

export function useServerExamSession(id: string) {
  const key = 'examsim.pending.' + id
  const state = useRef<PlayerState | null>(null)
  const pending = useRef<Pending>({})
  const running = useRef<Promise<boolean> | null>(null)
  const moving = useRef(false)
  const clockOffset = useRef(0)
  const startKey = useRef('')
  const [player, setPlayer] = useState<PlayerState | null>(null)
  const [draft, setDraft] = useState<Pending>({})
  const [now, setNow] = useState(Date.now())
  const [error, setError] = useState('')
  const [online, setOnline] = useState(navigator.onLine)
  const [saving, setSaving] = useState(false)
  const [conflict, setConflict] = useState<{ state: PlayerState; questionId: string } | null>(null)

  const savePending = useCallback((next: Pending) => {
    pending.current = next
    setDraft(next)
    try {
      if (Object.keys(next).length) localStorage.setItem(key, JSON.stringify(next))
      else localStorage.removeItem(key)
    } catch { /* Keep the pending changes in memory if storage is unavailable. */ }
  }, [key])

  const apply = useCallback((next: PlayerState) => {
    state.current = next
    clockOffset.current = Date.parse(next.serverTime) - Date.now()
    setNow(Date.now() + clockOffset.current)
    setPlayer(next)
    if (next.status === 'submitted') savePending({})
  }, [savePending])

  const report = useCallback((cause: unknown) => {
    setError(cause instanceof Error ? cause.message : 'The attempt could not be updated.')
  }, [])

  const sync = useCallback((): Promise<boolean> => {
    if (running.current) return running.current
    if (state.current?.status !== 'in_progress' || !Object.keys(pending.current).length) return Promise.resolve(true)
    if (!navigator.onLine) return Promise.resolve(false)
    setSaving(true)
    const operation = (async () => {
      let questionBeingSaved = ''
      try {
        while (Object.keys(pending.current).length) {
          const [questionId, item] = Object.entries(pending.current)[0]
          questionBeingSaved = questionId
          const saved = await attemptApi.save(id, questionId, item.revision, item.response)
          const current = state.current
          if (!current || current.status !== 'in_progress') return false
          const next = { ...pending.current }
          if (next[questionId] === item) delete next[questionId]
          else if (next[questionId]) next[questionId] = { ...next[questionId], revision: saved.revision }
          state.current = {
            ...current,
            questions: current.questions.map((question) => question.id === questionId ? {
              ...question, answer: { ...item.response, ...saved, timeSpentSeconds: question.answer?.timeSpentSeconds ?? 0 },
            } : question),
          }
          setPlayer(state.current)
          savePending(next)
        }
        setError('')
        return true
      } catch (cause) {
        report(cause)
        try {
          const next = await attemptApi.get(id)
          if (next.status === 'submitted') apply(next)
          else if (questionBeingSaved && cause instanceof ApiError && cause.code === 'revision_conflict') {
            setConflict({ state: next, questionId: questionBeingSaved })
          }
        } catch { /* Preserve the queued response while the API is unreachable. */ }
        return false
      }
    })().finally(() => { running.current = null; setSaving(false) })
    running.current = operation
    return operation
  }, [apply, id, report, savePending])

  useEffect(() => {
    const controller = new AbortController()
    try {
      const stored = localStorage.getItem(key)
      if (stored) savePending(JSON.parse(stored))
    } catch { /* An invalid queue does not prevent opening the server attempt. */ }
    attemptApi.get(id, controller.signal).then((next) => {
      if (!controller.signal.aborted) {
        apply(next)
        void sync()
      }
    }).catch((cause: unknown) => { if (!controller.signal.aborted) report(cause) })
    let checking = false
    let lastCheck = 0
    const tick = window.setInterval(() => {
      const time = Date.now() + clockOffset.current
      setNow(time)
      const current = state.current
      if (!current || current.status !== 'in_progress' || moving.current || running.current ||
          time < Date.parse(current.deadlineAt) || !navigator.onLine || checking || time - lastCheck < 2500) return
      checking = true
      lastCheck = time
      attemptApi.get(id, controller.signal).then((next) => {
        if (!controller.signal.aborted) apply(next)
      }).catch((cause: unknown) => { if (!controller.signal.aborted) report(cause) })
        .finally(() => { checking = false })
    }, 500)
    const connection = () => {
      setOnline(navigator.onLine)
      if (navigator.onLine) void sync()
    }
    window.addEventListener('online', connection)
    window.addEventListener('offline', connection)
    return () => {
      controller.abort()
      clearInterval(tick)
      window.removeEventListener('online', connection)
      window.removeEventListener('offline', connection)
    }
  }, [apply, id, key, report, savePending, sync])

  useEffect(() => {
    if (!Object.keys(draft).length) return
    const timer = window.setTimeout(() => { void sync() }, 450)
    return () => clearTimeout(timer)
  }, [draft, sync])

  const update = (questionId: string, patch: Partial<Response>) => {
    if (moving.current || state.current?.status !== 'in_progress' || Date.now() + clockOffset.current >= Date.parse(state.current.deadlineAt)) return false
    const previous = pending.current[questionId]
    const stored = state.current.questions.find((question) => question.id === questionId)?.answer
    const response = previous?.response ?? (stored ? { value: stored.value, flagged: stored.flagged, eliminated: stored.eliminated } : empty)
    savePending({ ...pending.current, [questionId]: { response: { ...response, ...patch }, revision: previous?.revision ?? stored?.revision ?? 0 } })
    return true
  }

  const act = async (action: () => Promise<PlayerState>) => {
    if (moving.current) return false
    moving.current = true
    try {
      if (!(await sync())) return false
      apply(await action())
      setError('')
      return true
    } catch (cause) {
      report(cause)
      return false
    } finally {
      moving.current = false
    }
  }

  let snapshot: Snapshot | null = null
  if (player) {
    const answers: Record<string, Response> = {}
    const secondsByQuestion: Record<string, number> = {}
    let savedAt = 0
    for (const question of player.questions) {
      if (!question.answer) continue
      const { value, flagged, eliminated, timeSpentSeconds, savedAt: date } = question.answer
      answers[question.id] = { value, flagged, eliminated }
      secondsByQuestion[question.id] = timeSpentSeconds
      if (date) savedAt = Math.max(savedAt, Date.parse(date))
    }
    snapshot = {
      attempt: {
        id, examVersionId: player.examId, settings: player.settings, status: player.status,
        startedAt: Date.parse(player.startedAt), deadlineAt: Date.parse(player.deadlineAt),
        submittedAt: player.submittedAt ? Date.parse(player.submittedAt) : undefined,
        submissionReason: player.submissionReason, answers, secondsByQuestion,
        enteredQuestionAt: Date.parse(player.currentQuestionEnteredAt),
        currentIndex: Math.max(0, player.questions.findIndex((question) => question.id === player.currentQuestionId)),
        savedAt: savedAt || undefined,
      },
      responses: { ...answers, ...Object.fromEntries(Object.entries(draft).map(([id, entry]) => [id, entry.response])) },
      pendingCount: Object.keys(draft).length,
    }
  }

  return {
    player, snapshot, error, online, now, saving, sync, update,
    resolveConflict: conflict ? (keepLocal: boolean) => {
      const { state: latest, questionId } = conflict
      const next = { ...pending.current }
      const answer = latest.questions.find((question) => question.id === questionId)?.answer
      if (keepLocal && next[questionId]) next[questionId] = { ...next[questionId], revision: answer?.revision ?? 0 }
      else delete next[questionId]
      apply(latest)
      savePending(next)
      setConflict(null)
      setError('')
    } : undefined,
    navigate: (index: number) => {
      const current = state.current
      const target = current?.questions[index]
      if (!target || !current) return false
      if (current.status === 'submitted') {
        apply({ ...current, currentQuestionId: target.id, serverTime: new Date(Date.now() + clockOffset.current).toISOString() })
        return true
      }
      return act(() => attemptApi.navigate(id, target.id))
    },
    submit: () => act(() => attemptApi.submit(id)),
    restart: async () => {
      const current = state.current
      if (!current || moving.current) return false
      moving.current = true
      try {
        startKey.current ||= crypto.randomUUID()
        const next = await attemptApi.start(current.examId, startKey.current)
        window.location.assign(attemptURL(next.id))
        return true
      } catch (cause) {
        report(cause)
        return false
      } finally { moving.current = false }
    },
  }
}
