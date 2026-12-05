import { useCallback, useEffect, useRef, useState } from 'react'
import { attemptStorageKey, mockExamApi } from './mockApi'
import type { ExamApi, ExamSettings, Response, Snapshot } from './types'

export function useExamSession(api: ExamApi = mockExamApi) {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null)
  const [error, setError] = useState('')
  const [online, setOnline] = useState(navigator.onLine)
  const [now, setNow] = useState(Date.now())
  const [saving, setSaving] = useState(false)
  const busy = useRef(false)
  const perform = useCallback((action: () => Snapshot, clearError = true) => {
    try {
      setSnapshot(action())
      if (clearError) setError('')
      return true
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : 'Unable to save on this device. Check browser storage.',
      )
      return false
    }
  }, [])
  const sync = useCallback(async () => {
    if (busy.current) return
    busy.current = true
    setSaving(true)
    try {
      await api.synchronize()
      perform(() => api.load(), false)
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : 'Unable to save responses.',
      )
    } finally {
      busy.current = false
      setSaving(false)
    }
  }, [api, perform])
  useEffect(() => {
    perform(() => api.load())
    const tick = setInterval(() => {
      setNow(Date.now())
      perform(() => api.load(), false)
      void sync()
    }, 1000)
    const connectionChanged = () => {
      setOnline(navigator.onLine)
      setNow(Date.now())
      if (navigator.onLine) void sync()
    }
    const resume = () => {
      setNow(Date.now())
      perform(() => api.load(), false)
      void sync()
    }
    const storageChanged = (event: StorageEvent) => {
      if (event.key === attemptStorageKey()) resume()
    }
    window.addEventListener('online', connectionChanged)
    window.addEventListener('offline', connectionChanged)
    window.addEventListener('storage', storageChanged)
    document.addEventListener('visibilitychange', resume)
    return () => {
      clearInterval(tick)
      window.removeEventListener('online', connectionChanged)
      window.removeEventListener('offline', connectionChanged)
      window.removeEventListener('storage', storageChanged)
      document.removeEventListener('visibilitychange', resume)
    }
  }, [api, perform, sync])
  const submit = async () => {
    try {
      await api.submit()
      perform(() => api.load())
      return true
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : 'Unable to submit the attempt.',
      )
      return false
    }
  }
  return {
    snapshot,
    online,
    now,
    saving: saving && Boolean(snapshot?.pendingCount),
    error,
    sync,
    submit,
    update: (id: string, patch: Partial<Response>) =>
      perform(() => api.updateResponse(id, patch)),
    navigate: (index: number) => perform(() => api.navigate(index)),
    restart: (settings: ExamSettings) => perform(() => api.start(settings)),
  }
}
