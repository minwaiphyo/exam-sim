import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Brand } from '../components/Brand'
import { Icon } from '../components/Icon'
import { Modal } from '../components/Modal'
import { UploadPaperDialog } from '../components/UploadPaperDialog'
import { attemptApi, attemptURL } from '../exam/attemptApi'
import type { ExamSettings } from '../exam/types'
import { importApi } from '../library/importApi'
import { ImportReviewDialog } from '../components/ImportReviewDialog'
import { dashboardApi, type AttemptSummary, type ExamDetail, type ExamListItem } from '../library/dashboardApi'
import {
  conversionProgress,
  fileSizeLabel,
  paperStatus,
  statusLabels,
  type Paper,
  type PaperStatus,
} from '../library/types'
import '../dashboard.css'

const PdfReference = lazy(() => import('../components/PdfReference'))
const groups: PaperStatus[] = ['ready', 'converting', 'needs_review', 'failed']
const questionTypeLabels = {
  multiple_choice: 'Multiple choice',
  short_answer: 'Short answer',
}

type DashboardPaper = {
  id: string
  title: string
  course: string | null
  demo: boolean
  questionCount?: number
  durationMinutes: number
  status: PaperStatus
} & (
  | { server: ExamListItem; local?: never }
  | { local: Paper; server?: never }
)

function SettingsDialog({
  initialSettings,
  availableTools,
  onClose,
  onSave,
}: {
  initialSettings: ExamSettings
  availableTools: ExamDetail['availableTools']
  onClose: () => void
  onSave: (settings: ExamSettings) => Promise<void>
}) {
  const [settings, setSettings] = useState(initialSettings)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  return (
    <Modal title="Assessment settings" onClose={onClose}>
      <form
        onSubmit={async (event) => {
          event.preventDefault()
          setSaving(true)
          try {
            await onSave(settings)
            onClose()
          } catch (cause) {
            setError(cause instanceof Error ? cause.message : 'Settings could not be saved. Please try again.')
          } finally {
            setSaving(false)
          }
        }}
      >
        <div className="modal-body">
          <p className="muted">
            Set the conditions for your next practice attempt.
          </p>
          <label className="field-label">
            Exam duration
            <select
              value={settings.durationMinutes}
              onChange={(event) =>
                setSettings({
                  ...settings,
                  durationMinutes: Number(event.target.value),
                })
              }
            >
              {[...new Set([1, 30, 60, 90, 120, initialSettings.durationMinutes])].sort((a, b) => a - b).map((minutes) => (
                <option key={minutes} value={minutes}>
                  {minutes} minutes
                </option>
              ))}
            </select>
          </label>
          {(
            [
              {
                key: 'backwardNavigation',
                disabled: false,
                title: 'Allow backward navigation',
                help: 'Revisit questions during the assessment.',
              },
              {
                key: 'basicCalculator',
                title: 'Enable basic calculator',
                help: availableTools.basicCalculator ? 'Available from the Tool Kit.' : 'No calculator is available for this exam.',
                disabled: !availableTools.basicCalculator,
              },
              {
                key: 'referenceSheet',
                title: 'Include reference sheet',
                help: availableTools.referenceSheet ? 'Open the reference PDF during the assessment.' : 'No reference sheet is attached.',
                disabled: !availableTools.referenceSheet,
              },
            ] as const
          ).map((setting) => (
            <label className="setting-toggle" key={setting.key}>
              <input
                type="checkbox"
                checked={settings[setting.key]}
                disabled={setting.disabled || saving}
                onChange={(event) =>
                  setSettings({
                    ...settings,
                    [setting.key]: event.target.checked,
                  })
                }
              />
              <span>
                <strong>{setting.title}</strong>
                <small>{setting.help}</small>
              </span>
            </label>
          ))}
          {error && (
            <p role="alert" className="warning-text">
              {error}
            </p>
          )}
        </div>
        <footer className="modal-footer">
          <button type="button" className="button secondary" onClick={onClose}>
            Cancel
          </button>
          <button className="button primary" disabled={saving}>
            {saving ? 'Saving…' : 'Save settings'}
          </button>
        </footer>
      </form>
    </Modal>
  )
}

export function DashboardPage({ email }: { email: string }) {
  const [exams, setExams] = useState<ExamListItem[]>([])
  const [localPapers, setLocalPapers] = useState<Paper[]>([])
  const [selectedId, setSelectedId] = useState(() => {
    try {
      const saved = sessionStorage.getItem(`examsim.selected-paper:${encodeURIComponent(email)}`)
      return saved ?? ''
    } catch {
      return ''
    }
  })
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const now = Date.now()
  const [error, setError] = useState('')
  const [listError, setListError] = useState('')
  const [loadingExams, setLoadingExams] = useState(true)
  const [loadingLocal, setLoadingLocal] = useState(true)
  const [listRequest, setListRequest] = useState(0)
  const [detailRequest, setDetailRequest] = useState(0)
  const [examDetail, setExamDetail] = useState<
    { id: string; data: ExamDetail } | { id: string; error: string }
  >()
  const [modal, setModal] = useState<
    'upload' | 'source' | 'settings' | 'review' | 'help' | 'retry' | 'history' | 'delete' | null
  >(null)
  const [starting, setStarting] = useState(false)
  const deletedPapers = useRef(new Set<string>())
  const startRequest = useRef(false)
  const startKey = useRef<{ examId: string; key: string } | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    dashboardApi.list(controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setExams(items.filter((item) => !deletedPapers.current.has(item.id)))
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted)
          setListError(cause instanceof Error ? cause.message : 'Your exams could not be loaded.')
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoadingExams(false)
      })
    return () => controller.abort()
  }, [listRequest])

  useEffect(() => {
    const controller = new AbortController()
    let running = false
    const refresh = async () => {
      if (running || controller.signal.aborted) return
      running = true
      try {
        const papers = await importApi.list(controller.signal)
        if (!controller.signal.aborted) setLocalPapers(papers.filter((paper) => !deletedPapers.current.has(paper.id)))
      } catch (cause) {
        if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Unable to load imports.')
      } finally {
        running = false
        if (!controller.signal.aborted) setLoadingLocal(false)
      }
    }
    void refresh()
    const timer = window.setInterval(() => { if (!document.hidden) void refresh() }, 2000)
    return () => { controller.abort(); clearInterval(timer) }
  }, [])

  const loading = loadingExams || loadingLocal
  const papers: DashboardPaper[] = [
    ...exams.map((item) => ({
      id: item.id,
      title: item.title,
      course: item.course,
      demo: item.isDemo,
      questionCount: item.questionCount,
      durationMinutes: item.durationMinutes,
      status: 'ready' as const,
      server: item,
    })),
    ...localPapers.filter((paper) => !exams.some((exam) => exam.id === paper.id)).map((paper) => ({
      id: paper.id,
      title: paper.title,
      course: paper.course,
      demo: paper.demo,
      questionCount: paper.questionCount,
      durationMinutes: paper.settings.durationMinutes,
      status: paperStatus(paper, now),
      local: paper,
    })),
  ]
  const selected = papers.find((paper) => paper.id === selectedId) ?? (loading ? undefined : papers[0])
  const localPaper = selected?.local
  const selectedExam = selected?.server
  const serverExamId = selectedExam?.id
  const detail = serverExamId && examDetail?.id === serverExamId && 'data' in examDetail
    ? examDetail.data
    : undefined
  const detailError = serverExamId && examDetail?.id === serverExamId && 'error' in examDetail
    ? examDetail.error
    : undefined

  useEffect(() => {
    if (!serverExamId) return
    const controller = new AbortController()
    dashboardApi.get(serverExamId, controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) setExamDetail({ id: serverExamId, data })
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted)
          setExamDetail({
            id: serverExamId,
            error: cause instanceof Error ? cause.message : 'This exam could not be loaded.',
          })
      })
    return () => controller.abort()
  }, [serverExamId, detailRequest])

  const filename = localPaper?.filename ?? detail?.sourcePdf?.filename
  const sourceUrl = localPaper?.sourceUrl ?? detail?.sourcePdf?.url

  const visible = papers.filter(
    (paper) =>
      `${paper.title} ${paper.local?.filename ?? ''} ${paper.course ?? ''}`
        .toLowerCase()
        .includes(query.toLowerCase()) &&
      (filter === 'all' || paper.status === filter),
  )
  const status = selected?.status ?? 'ready'
  const canOpen = Boolean(detail && selectedExam)
  const active = selectedExam?.activeAttempt
  const completed = !active && selectedExam?.latestAttempt?.status === 'submitted'
  const settings = active?.settings ?? detail?.settings
  const progress = localPaper?.progress ?? 0

  const changeConversion = async (id: string, action: 'retry' | 'cancel') => {
    try {
      const updated = await importApi[action](id)
      setLocalPapers((current) => current.map((paper) => paper.id === id ? updated : paper))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Conversion status could not be changed.')
    }
  }

  const saveSettings = async (id: string, next: ExamSettings) => {
    const { examId, ...saved } = await dashboardApi.saveSettings(id, next)
    setExams((current) =>
      current.map((item) =>
        item.id === examId ? { ...item, durationMinutes: saved.durationMinutes } : item,
      ),
    )
    setExamDetail((current) =>
      current?.id === examId && 'data' in current
        ? { id: examId, data: { ...current.data, settings: saved } }
        : current,
    )
  }

  const startExam = async (fresh = false) => {
    if (!selectedExam || !canOpen || startRequest.current) return
    const previous = !fresh && (active ?? selectedExam.latestAttempt)
    if (previous) {
      window.location.assign(attemptURL(previous.id))
      return
    }
    startRequest.current = true
    setStarting(true)
    setError('')
    try {
      if (startKey.current?.examId !== selectedExam.id) startKey.current = { examId: selectedExam.id, key: crypto.randomUUID() }
      const attempt = await attemptApi.start(selectedExam.id, startKey.current.key)
      window.location.assign(attemptURL(attempt.id))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'The attempt could not be started.')
    } finally {
      setStarting(false)
      startRequest.current = false
    }
  }

  const selectPaper = (id: string) => {
    setSelectedId(id)
    try {
      sessionStorage.setItem(`examsim.selected-paper:${encodeURIComponent(email)}`, id)
    } catch {
      /* Selection persistence is optional. */
    }
    setModal(null)
  }

  return (
    <div className="dashboard-app">
      <header className="dashboard-header">
        <Brand />
        <div className="dashboard-header-right">
          <button className="dashboard-help" onClick={() => setModal('help')}>
            <Icon name="info" size={17} />
            <span>Help</span>
          </button>
          <a className="dashboard-user" href="/auth" aria-label="Open sign in">
            <span className="avatar">{email.slice(0, 2).toUpperCase()}</span>
            <span>
              {email}
              <small>Personal workspace</small>
            </span>
          </a>
          <button
            className="dashboard-help"
            onClick={async () => {
              try {
                const response = await fetch('/api/auth/logout', {
                  method: 'POST',
                  credentials: 'same-origin',
                })
                if (!response.ok)
                  throw new Error('Could not sign out. Please try again.')
                // Keep account-scoped answers and PDFs for the next sign-in.
                sessionStorage.removeItem('examsim.account')
                window.location.assign('/auth')
              } catch (cause) {
                setError(
                  cause instanceof Error
                    ? cause.message
                    : 'Could not sign out.',
                )
              }
            }}
          >
            Sign out
          </button>
        </div>
      </header>

      <aside className="papers-sidebar" aria-label="Uploaded papers">
        <div className="papers-sidebar-heading">
          <div>
            <h1>
              My papers <span>{papers.length}</span>
            </h1>
            <p>Your PDFs, ready for practice.</p>
          </div>
        </div>
        <div className="paper-search">
          <Icon name="search" size={17} />
          <input
            aria-label="Search papers"
            type="search"
            placeholder="Search your papers"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        </div>
        <div className="paper-filter">
          <span>UPLOADED PAPERS</span>
          <select
            aria-label="Filter papers"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
          >
            <option value="all">All statuses</option>
            {groups.map((group) => (
              <option key={group} value={group}>
                {statusLabels[group]}
              </option>
            ))}
          </select>
        </div>
        <nav className="paper-list" aria-label="Paper library">
          {loading ? (
            <p className="library-empty" role="status">
              Loading your papers…
            </p>
          ) : (
            groups.map((group) => {
              const items = visible.filter(
                (paper) => paper.status === group,
              )
              return (
                items.length > 0 && (
                  <section className="paper-group" key={group}>
                    <h2>
                      <span className={`paper-status-dot ${group}`} />
                      {statusLabels[group]}
                      <span>{items.length}</span>
                    </h2>
                    {items.map((paper) => (
                      <button
                        className={`paper-item ${paper.id === selected?.id ? 'selected' : ''}`}
                        key={paper.id}
                        aria-current={
                          paper.id === selected?.id ? 'true' : undefined
                        }
                        onClick={() => selectPaper(paper.id)}
                      >
                        <span className="paper-item-icon">
                          <Icon name="file" size={21} />
                        </span>
                        <span className="paper-item-copy">
                          <span className="paper-course">
                            {paper.course}
                            {paper.demo && <small>DEMO</small>}
                          </span>
                          <strong>{paper.title}</strong>
                          <span className="paper-item-meta">
                            {group === 'ready'
                              ? `${paper.questionCount} questions · ${paper.durationMinutes} min`
                              : group === 'converting' && paper.local
                                ? `Converting PDF · ${conversionProgress(paper.local, now)}%`
                                : group === 'needs_review'
                                  ? 'Check questions before practising'
                                  : 'Conversion needs your attention'}
                          </span>
                          {group === 'converting' && paper.local && (
                            <span className="mini-progress">
                              <span
                                style={{
                                  width: `${conversionProgress(paper.local, now)}%`,
                                }}
                              />
                            </span>
                          )}
                        </span>
                        <Icon
                          name={
                            group === 'ready'
                              ? 'check'
                              : group === 'failed'
                                ? 'alert'
                                : 'chevronRight'
                          }
                          size={15}
                        />
                      </button>
                    ))}
                  </section>
                )
              )
            })
          )}
          {!loading && !visible.length && (
            <div className="library-empty">
              <Icon name="search" size={25} />
              <strong>No papers found</strong>
              <p>Try another name or status.</p>
              <button
                className="text-button"
                onClick={() => {
                  setQuery('')
                  setFilter('all')
                }}
              >
                Clear filters
              </button>
            </div>
          )}
        </nav>
        <div className="sidebar-upload">
          <button className="button primary" onClick={() => setModal('upload')}>
            <Icon name="upload" size={17} />
            Upload paper
          </button>
          <span>Turn a PDF into your next practice exam.</span>
        </div>
      </aside>

      <main className="dashboard-main" id="dashboard-main">
        {(listError || error) && (
          <div className="error-banner" role="alert">
            {listError || error}
            {listError && (
              <button className="text-button" onClick={() => {
                setListError('')
                setLoadingExams(true)
                setListRequest((request) => request + 1)
              }}>
                Try again
              </button>
            )}
          </div>
        )}
        {selected && (
          <>
            <div className="dashboard-breadcrumb">
              <span>My papers</span>
              <Icon name="chevronRight" size={13} />
              <span>{selected.course ?? selected.title}</span>
            </div>
            <section className="paper-overview">
              <div>
                <span className="paper-overline">
                  {selected.course && <>{selected.course} <span>·</span>{' '}</>}
                  {selected.demo ? 'SAMPLE PAPER' : localPaper ? 'YOUR UPLOADED PAPER' : 'YOUR PAPER'}
                </span>
                <h1>{selected.title}</h1>
                {filename && (
                  <p>
                    <Icon name="file" size={15} />
                    {filename}
                    {localPaper && <><span>·</span>{fileSizeLabel(localPaper.size)}</>}
                    {localPaper?.pageCount && <><span>·</span>{localPaper.pageCount} pages</>}
                  </p>
                )}
              </div>
              {!completed && (
                <span className={`paper-status-pill ${status}`}>
                  <span className={`paper-status-dot ${status}`} />
                  {active ? 'Attempt in progress' : statusLabels[status]}
                </span>
              )}
            </section>

            {selectedExam && !detail ? (
              detailError ? (
                <div className="error-banner" role="alert">
                  {detailError}
                  <button className="text-button" onClick={() => {
                    setExamDetail(undefined)
                    setDetailRequest((request) => request + 1)
                  }}>
                    Try again
                  </button>
                </div>
              ) : <p role="status">Loading exam details…</p>
            ) : status === 'ready' && settings ? (
              <>
                <section className="assessment-settings">
                  <div className="dashboard-section-heading">
                    <h2>Exam settings</h2>
                    <button
                      className="text-button"
                      disabled={Boolean(active)}
                      onClick={() => setModal('settings')}
                    >
                      <Icon name="settings" size={14} />
                      Configure
                    </button>
                  </div>
                  <div className="exam-setting-tiles">
                    <div>
                      <Icon name="clock" size={28} />
                      <strong>{settings.durationMinutes} minutes</strong>
                      <span>Time limit</span>
                    </div>
                    <div>
                      <Icon name="arrows" size={28} />
                      <strong>
                        {settings.backwardNavigation
                          ? 'Free navigation'
                          : 'Forward only'}
                      </strong>
                      <span>Question navigation</span>
                    </div>
                    <div>
                      <Icon name="calculator" size={28} />
                      <strong>
                        {settings.basicCalculator
                          ? 'Basic calculator'
                          : 'No calculator'}
                      </strong>
                      <span>
                        {settings.basicCalculator
                          ? 'Available in Tool Kit'
                          : 'Not permitted'}
                      </span>
                    </div>
                    <div>
                      <Icon name="file" size={28} />
                      <strong>
                        {settings.referenceSheet
                          ? 'Reference sheet'
                          : 'No reference sheet'}
                      </strong>
                      <span>
                        {settings.referenceSheet
                          ? '1 PDF attachment'
                          : 'No attachment'}
                      </span>
                    </div>
                  </div>
                </section>
                <div className="dashboard-detail-columns">
                  <section>
                    <h2>Exam details</h2>
                    <dl className="exam-details-table">
                      <div>
                        <dt>Questions</dt>
                        <dd>{selected.questionCount}</dd>
                      </div>
                      {detail && detail.questionTypes.length > 0 && (
                        <div>
                          <dt>Question types</dt>
                          <dd>{detail.questionTypes.map((type) => questionTypeLabels[type]).join(', ')}</dd>
                        </div>
                      )}
                      <div>
                        <dt>Layout</dt>
                        <dd>Examplify</dd>
                      </div>
                      <div>
                        <dt>Grading</dt>
                        <dd>Answer review · MCQ score when a key is available</dd>
                      </div>
                    </dl>
                  </section>
                  <section>
                    <h2>Before you begin</h2>
                    <ul className="before-exam-list">
                      <li>
                        <Icon name="check" size={16} />
                        <span>Questions have been checked and are ready.</span>
                      </li>
                      <li>
                        <Icon name="check" size={16} />
                        <span>Responses save as you work.</span>
                      </li>
                      <li>
                        <Icon name="check" size={16} />
                        <span>The exam ends when your time runs out.</span>
                      </li>
                    </ul>
                    {active && (
                      <p className="active-attempt-note">
                        This attempt has its original settings and deadline.
                      </p>
                    )}
                  </section>
                </div>
                <div className="dashboard-start-card">
                  <span className="start-card-icon">
                    <Icon name={completed ? 'check' : 'book'} size={26} />
                  </span>
                  <div>
                    <h2>
                      {active
                        ? 'Pick up where you left off.'
                        : completed
                          ? 'Your practice is complete.'
                          : 'Ready when you are.'}
                    </h2>
                    <p>
                      {active ? 'Resume your saved responses with the original deadline.'
                        : completed ? 'Review your submitted responses.' : 'Check your settings, then start the assessment.'}
                    </p>
                  </div>
                  <div className="dashboard-start-actions">
                    {selectedExam?.latestAttempt && <button className="button secondary" onClick={() => setModal('history')}>Attempt history</button>}
                    {completed ? (
                      <>
                        <button
                          className="button secondary"
                          disabled={!canOpen || starting}
                          onClick={() => startExam()}
                        >
                          Review attempt
                        </button>
                        <button
                          className="button primary"
                          disabled={!canOpen || starting}
                          onClick={() => setModal('retry')}
                        >
                          <Icon name="reset" size={16} />
                          Try again
                        </button>
                      </>
                    ) : (
                      <button
                        className="button primary"
                        disabled={!canOpen || starting}
                        onClick={() => startExam()}
                      >
                        {active ? 'Resume assessment' : 'Start assessment'}
                        <Icon name="arrowRight" size={17} />
                      </button>
                    )}
                  </div>
                </div>
              </>
            ) : localPaper && (
              <section className={`conversion-card ${status}`}>
                <div className="conversion-card-heading">
                  <span className="conversion-state-icon">
                    <Icon
                      name={
                        status === 'failed'
                          ? 'alert'
                          : status === 'converting'
                            ? 'settings'
                            : 'file'
                      }
                      size={28}
                    />
                  </span>
                  <div>
                    <h2>
                      {status === 'converting'
                        ? 'Your paper is taking shape.'
                        : status === 'needs_review'
                          ? 'A quick review comes next.'
                          : 'This paper needs another look.'}
                    </h2>
                    <p>
                      {status === 'converting'
                        ? 'Preparing your PDF for an editable practice assessment.'
                        : status === 'needs_review'
                          ? 'Check the questions, answer choices, and diagrams before starting an exam.'
                          : localPaper.error}
                    </p>
                  </div>
                </div>
                {status === 'converting' && (
                  <>
                    <div className="conversion-progress-label">
                      <span>
                        {progress < 35
                          ? 'Reading document pages'
                          : progress < 75
                            ? 'Preparing question extraction'
                            : 'Preparing review draft'}
                      </span>
                      <strong>{progress}%</strong>
                    </div>
                    <progress
                      max="100"
                      value={progress}
                      aria-label="PDF conversion progress"
                    />
                    <p className="conversion-small-note">
                      You can select another paper while conversion runs.
                    </p>
                    <button type="button" className="button secondary" onClick={() => void changeConversion(localPaper.id, 'cancel')}>
                      Cancel conversion
                    </button>
                  </>
                )}
                {status === 'needs_review' && (
                  <>
                    <div className="review-checklist">
                      <span>
                        <Icon name="file" size={17} />
                        {localPaper.pageCount
                          ? `${localPaper.pageCount} PDF pages`
                          : 'Original PDF preserved'}
                      </span>
                      <span>
                        <Icon name="eyeOff" size={17} />
                        Review required
                      </span>
                    </div>
                    <p className="conversion-small-note">
                      Check the extracted questions against the original PDF before practising.
                    </p>
                    <button
                      className="button primary"
                      onClick={() => setModal('review')}
                    >
                      Review conversion
                      <Icon name="arrowRight" size={16} />
                    </button>
                  </>
                )}
                {status === 'failed' && (
                  <>
                    <p className="conversion-small-note">
                      Your original PDF is still available. You can retry conversion.
                    </p>
                    <button
                      className="button primary"
                      onClick={() => void changeConversion(localPaper.id, 'retry')}
                    >
                      <Icon name="reset" size={16} />
                      Retry conversion
                    </button>
                  </>
                )}
              </section>
            )}

            <section className="source-paper-card">
              <div className="source-paper-icon">
                <Icon name="file" size={23} />
                <span>PDF</span>
              </div>
              <div>
                <h2>Original paper</h2>
                <p>{filename}</p>
                <small>
                  {sourceUrl
                    ? 'Keep the source close by to check diagrams, tables, and extracted text.'
                    : 'No source PDF is attached.'}
                </small>
              </div>
              <div className="source-paper-actions">
                <button
                  className="button secondary"
                  disabled={!sourceUrl}
                  onClick={() => setModal('source')}
                >
                  View PDF
                  <Icon name="chevronRight" size={15} />
                </button>
                {!selected.demo && (
                  <button className="button secondary delete-paper" onClick={() => setModal('delete')}>
                    Delete
                  </button>
                )}
              </div>
            </section>
          </>
        )}
      </main>

      {modal === 'upload' && (
        <UploadPaperDialog
          onClose={() => setModal(null)}
          onUploaded={(paper) => {
            setLocalPapers((current) => [paper, ...current])
            selectPaper(paper.id)
            setFilter('all')
            setQuery('')
          }}
        />
      )}
      {modal === 'delete' && selected && !selected.demo && (
        <DeletePaperDialog
          title={selected.title}
          onClose={() => setModal(null)}
          onDelete={async () => {
            await dashboardApi.remove(selected.id)
            deletedPapers.current.add(selected.id)
            setExams((current) => current.filter((paper) => paper.id !== selected.id))
            setLocalPapers((current) => current.filter((paper) => paper.id !== selected.id))
            selectPaper('')
          }}
        />
      )}
      {modal === 'source' && selected && sourceUrl && (
        <Modal title="Original paper" wide onClose={() => setModal(null)}>
          <div className="reference-info">
            <span>
              <Icon name="file" size={16} />
              {filename}
            </span>
            <span>Read only</span>
          </div>
          <Suspense fallback={<p className="pdf-message">Loading your PDF…</p>}>
            <PdfReference key={sourceUrl} url={sourceUrl} />
          </Suspense>
          <div className="reference-fallback">
            <a href={sourceUrl} target="_blank" rel="noreferrer">
              Open original PDF in a new tab
            </a>
            <span>Original document · no edits applied</span>
          </div>
        </Modal>
      )}
      {modal === 'settings' && detail && (
        <SettingsDialog
          key={detail.id}
          initialSettings={detail.settings}
          availableTools={detail.availableTools}
          onClose={() => setModal(null)}
          onSave={(settings) => saveSettings(detail.id, settings)}
        />
      )}
      {modal === 'history' && selectedExam && <AttemptHistory examId={selectedExam.id} onClose={() => setModal(null)} />}
      {modal === 'retry' && completed && canOpen && (
        <Modal
          title="Try this assessment again?"
          onClose={() => setModal(null)}
        >
          <div className="modal-body">
            <p>Start a fresh timed attempt using the current exam settings.</p>
            <p className="muted">
              Your previous attempt and its responses stay saved.
            </p>
          </div>
          <footer className="modal-footer">
            <button className="button secondary" onClick={() => setModal(null)}>
              Cancel
            </button>
            <button className="button primary" disabled={starting} onClick={() => void startExam(true)}>
              Start new attempt
            </button>
          </footer>
        </Modal>
      )}
      {modal === 'review' && localPaper && (
        <ImportReviewDialog paper={localPaper} onClose={() => setModal(null)} onPublished={(id) => {
          setLocalPapers((current) => current.filter((paper) => paper.id !== id))
          selectPaper(id)
          setListRequest((current) => current + 1)
        }} />
      )}
      {modal === 'help' && (
        <Modal
          title="Your paper, your practice exam"
          onClose={() => setModal(null)}
        >
          <div className="modal-body">
            <ol className="dashboard-help-steps">
              <li>
                <strong>Upload your PDF.</strong>
                <p>Add a question paper, answer document, or combined paper.</p>
              </li>
              <li>
                <strong>Convert and check.</strong>
                <p>
                  The import worker extracts questions and uses OCR for
                  scans. Review the result before practising.
                </p>
              </li>
              <li>
                <strong>Practise under exam conditions.</strong>
                <p>
                  Set your time limit and tools, complete the attempt, then
                  review your responses.
                </p>
              </li>
            </ol>
          </div>
          <footer className="modal-footer">
            <button className="button primary" onClick={() => setModal(null)}>
              Got it
            </button>
          </footer>
        </Modal>
      )}
    </div>
  )
}

function DeletePaperDialog({ title, onClose, onDelete }: {
  title: string
  onClose: () => void
  onDelete: () => Promise<void>
}) {
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState('')
  return (
    <Modal title="Delete uploaded paper?" onClose={() => { if (!deleting) onClose() }}>
      <div className="modal-body">
        <p>Delete <strong>{title}</strong> and its PDFs, questions, saved attempts, and answers? This action is permanent.</p>
        {error && <p className="upload-error" role="alert">{error}</p>}
      </div>
      <footer className="modal-footer">
        <button className="button secondary" disabled={deleting} onClick={onClose}>Cancel</button>
        <button className="button danger" disabled={deleting} onClick={async () => {
          setDeleting(true)
          setError('')
          try {
            await onDelete()
          } catch (cause) {
            setError(cause instanceof Error ? cause.message : 'The paper could not be deleted.')
            setDeleting(false)
          }
        }}>
          {deleting ? 'Deleting…' : 'Delete paper'}
        </button>
      </footer>
    </Modal>
  )
}

function AttemptHistory({ examId, onClose }: { examId: string; onClose: () => void }) {
  const [attempts, setAttempts] = useState<AttemptSummary[]>()
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    attemptApi.history(examId, controller.signal).then(setAttempts).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Unable to load attempt history.')
    })
    return () => controller.abort()
  }, [examId])
  return (
    <Modal title="Attempt history" onClose={onClose}>
      <div className="modal-body">
        {error && <p role="alert">{error}</p>}
        {!error && !attempts && <p role="status">Loading attempts…</p>}
        {attempts?.length === 0 && <p>No attempts yet.</p>}
        {attempts && attempts.length > 0 && <ul>
          {attempts.map((attempt) => (
            <li key={attempt.id}>
              <a href={attemptURL(attempt.id)}>
                {attempt.status === 'submitted' ? 'Review' : 'Resume'} attempt from {new Date(attempt.startedAt).toLocaleString()}
              </a>
            </li>
          ))}
        </ul>}
      </div>
    </Modal>
  )
}
