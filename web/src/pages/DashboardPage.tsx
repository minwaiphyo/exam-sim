import { lazy, Suspense, useEffect, useState } from 'react'
import { Brand } from '../components/Brand'
import { Icon } from '../components/Icon'
import { Modal } from '../components/Modal'
import { UploadPaperDialog } from '../components/UploadPaperDialog'
import { defaultSettings } from '../exam/fixtures'
import { attemptStorageKey, mockExamApi } from '../exam/mockApi'
import type { Attempt, ExamSettings } from '../exam/types'
import { mockLibrary } from '../library/mockLibrary'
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

function SettingsDialog({
  paper,
  onClose,
  onSave,
}: {
  paper: Paper
  onClose: () => void
  onSave: (settings: ExamSettings) => Promise<void>
}) {
  const [settings, setSettings] = useState(paper.settings)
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
          } catch {
            setError('Settings could not be saved. Please try again.')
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
              {[1, 30, 60, 90, 120].map((minutes) => (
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
                title: 'Allow backward navigation',
                help: 'Revisit questions during the assessment.',
              },
              {
                key: 'basicCalculator',
                title: 'Enable basic calculator',
                help: 'Available from the Tool Kit.',
              },
              {
                key: 'referenceSheet',
                title: 'Include reference sheet',
                help: 'Use the demo CS101 quick-reference PDF.',
              },
            ] as const
          ).map((setting) => (
            <label className="setting-toggle" key={setting.key}>
              <input
                type="checkbox"
                checked={settings[setting.key]}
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
  const [papers, setPapers] = useState<Paper[]>([])
  const [selectedId, setSelectedId] = useState(() => {
    try {
      return (
        sessionStorage.getItem(
          `examsim.selected-paper:${encodeURIComponent(email)}`,
        ) ?? 'cs101-practice'
      )
    } catch {
      return 'cs101-practice'
    }
  })
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('all')
  const [now, setNow] = useState(Date.now())
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [modal, setModal] = useState<
    'upload' | 'source' | 'settings' | 'review' | 'help' | 'retry' | null
  >(null)
  const [localSource, setLocalSource] = useState<{
    paperId: string
    url: string
  } | null>(null)
  const [existing, setExisting] = useState<Attempt | null>(null)

  const load = async () => {
    try {
      setPapers(await mockLibrary.list())
      setError('')
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : 'Your papers could not be loaded.',
      )
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    void load()
    try {
      if (localStorage.getItem(attemptStorageKey()))
        setExisting(mockExamApi.load().attempt)
    } catch {
      /* The exam screen reports invalid attempt storage. */
    }
    const tick = setInterval(() => {
      setNow(Date.now())
      try {
        if (localStorage.getItem(attemptStorageKey())) {
          void mockExamApi
            .synchronize()
            .then((snapshot) => setExisting(snapshot.attempt))
            .catch(() => {})
        }
      } catch {
        /* The exam screen reports storage failures. */
      }
    }, 500)
    return () => clearInterval(tick)
  }, [])
  const selected = papers.find((paper) => paper.id === selectedId) ?? papers[0]
  const sourceUrl = selected?.file
    ? localSource?.paperId === selected.id
      ? localSource.url
      : ''
    : (selected?.sourceUrl ?? '')
  useEffect(() => {
    if (!selected) return
    if (selected.file) {
      const url = URL.createObjectURL(selected.file)
      setLocalSource({ paperId: selected.id, url })
      return () => URL.revokeObjectURL(url)
    }
    setLocalSource(null)
  }, [selected?.id, selected?.file, selected?.sourceUrl])

  const visible = papers.filter(
    (paper) =>
      `${paper.title} ${paper.filename} ${paper.course}`
        .toLowerCase()
        .includes(query.toLowerCase()) &&
      (filter === 'all' || paperStatus(paper, now) === filter),
  )
  const status = selected ? paperStatus(selected, now) : 'ready'
  const isSample = selected?.id === 'cs101-practice'
  const active =
    isSample && existing?.status === 'in_progress' && existing.deadlineAt > now
      ? existing
      : null
  const completed =
    isSample && existing?.status === 'submitted' ? existing : null
  const settings = active?.settings ?? selected?.settings ?? defaultSettings
  const progress = selected ? conversionProgress(selected, now) : 0
  const updatePaper = async (paper: Paper) => {
    await mockLibrary.save(paper)
    setPapers((current) =>
      current.map((item) => (item.id === paper.id ? paper : item)),
    )
  }
  const startExam = (fresh = false) => {
    try {
      if (fresh || (!active && !completed)) mockExamApi.start(settings)
      window.location.assign('/exam')
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : 'The attempt could not be started.',
      )
    }
  }
  const selectPaper = (paper: Paper) => {
    setSelectedId(paper.id)
    try {
      sessionStorage.setItem(
        `examsim.selected-paper:${encodeURIComponent(email)}`,
        paper.id,
      )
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
                (paper) => paperStatus(paper, now) === group,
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
                        onClick={() => selectPaper(paper)}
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
                              ? `${paper.questionCount} questions · ${paper.settings.durationMinutes} min`
                              : group === 'converting'
                                ? `Converting PDF · ${conversionProgress(paper, now)}%`
                                : group === 'needs_review'
                                  ? 'Check questions before practising'
                                  : 'Conversion needs your attention'}
                          </span>
                          {group === 'converting' && (
                            <span className="mini-progress">
                              <span
                                style={{
                                  width: `${conversionProgress(paper, now)}%`,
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
        {error && (
          <div className="error-banner" role="alert">
            {error}
            <button className="text-button" onClick={() => void load()}>
              Try again
            </button>
          </div>
        )}
        {selected && (
          <>
            <div className="dashboard-breadcrumb">
              <span>My papers</span>
              <Icon name="chevronRight" size={13} />
              <span>{selected.course}</span>
            </div>
            <section className="paper-overview">
              <div>
                <span className="paper-overline">
                  {selected.course} <span>·</span>{' '}
                  {selected.demo ? 'SAMPLE PAPER' : 'YOUR UPLOADED PAPER'}
                </span>
                <h1>{selected.title}</h1>
                <p>
                  <Icon name="file" size={15} />
                  {selected.filename}
                  <span>·</span>
                  {fileSizeLabel(selected.size)}
                  {selected.pageCount && (
                    <>
                      <span>·</span>
                      {selected.pageCount} pages
                    </>
                  )}
                </p>
              </div>
              {!completed && (
                <span className={`paper-status-pill ${status}`}>
                  <span className={`paper-status-dot ${status}`} />
                  {active ? 'Attempt in progress' : statusLabels[status]}
                </span>
              )}
            </section>

            {status === 'ready' ? (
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
                      <div>
                        <dt>Question types</dt>
                        <dd>Multiple choice, short answer</dd>
                      </div>
                      <div>
                        <dt>Paper version</dt>
                        <dd>Version 1</dd>
                      </div>
                      <div>
                        <dt>Layout</dt>
                        <dd>Examplify</dd>
                      </div>
                      <div>
                        <dt>Grading</dt>
                        <dd>MCQ score + answer review</dd>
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
                        <span>Your responses save as you work.</span>
                      </li>
                      <li>
                        <Icon name="check" size={16} />
                        <span>The exam ends when your time runs out.</span>
                      </li>
                    </ul>
                    {active && (
                      <p className="active-attempt-note">
                        Your attempt timer is still running. Resume to continue
                        with its original settings.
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
                      {active
                        ? 'Your saved responses and original deadline will be restored.'
                        : completed
                          ? 'Review your submitted answers and available solutions.'
                          : 'Settle in, check your settings, and start your practice assessment.'}
                    </p>
                  </div>
                  <div className="dashboard-start-actions">
                    {completed ? (
                      <>
                        <button
                          className="button secondary"
                          onClick={() => startExam()}
                        >
                          Review attempt
                        </button>
                        <button
                          className="button primary"
                          onClick={() => setModal('retry')}
                        >
                          <Icon name="reset" size={16} />
                          Try again
                        </button>
                      </>
                    ) : (
                      <button
                        className="button primary"
                        onClick={() => startExam()}
                      >
                        {active ? 'Resume assessment' : 'Start assessment'}
                        <Icon name="arrowRight" size={17} />
                      </button>
                    )}
                  </div>
                </div>
              </>
            ) : (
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
                          : selected.error}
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
                      You can select another paper while this runs. Progress is
                      simulated in this demo.
                    </p>
                  </>
                )}
                {status === 'needs_review' && (
                  <>
                    <div className="review-checklist">
                      <span>
                        <Icon name="file" size={17} />
                        {selected.pageCount
                          ? `${selected.pageCount} PDF pages`
                          : 'Original PDF preserved'}
                      </span>
                      <span>
                        <Icon name="eyeOff" size={17} />
                        Review required
                      </span>
                    </div>
                    <p className="conversion-small-note">
                      {selected.demo
                        ? 'This sample shows the review stage of the import workflow.'
                        : 'Your PDF has been added successfully. Editable question extraction and OCR require the backend; this demo does not generate questions from your file.'}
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
                      Your source paper is still in the library. Retry to
                      restart the demo conversion.
                    </p>
                    <button
                      className="button primary"
                      onClick={() =>
                        void updatePaper({
                          ...selected,
                          status: 'converting',
                          conversionStartedAt: Date.now(),
                          error: undefined,
                        }).catch(() =>
                          setError(
                            'Conversion could not be restarted. Please try again.',
                          ),
                        )
                      }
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
                <p>{selected.filename}</p>
                <small>
                  {sourceUrl
                    ? 'Keep the source close by to check diagrams, tables, and extracted text.'
                    : 'This sample illustrates a library state. No source PDF is attached.'}
                </small>
              </div>
              <button
                className="button secondary"
                disabled={!sourceUrl}
                onClick={() => setModal('source')}
              >
                View PDF
                <Icon name="chevronRight" size={15} />
              </button>
            </section>
          </>
        )}
      </main>

      {modal === 'upload' && (
        <UploadPaperDialog
          onClose={() => setModal(null)}
          onUploaded={(paper) => {
            setPapers((current) => [paper, ...current])
            selectPaper(paper)
            setFilter('all')
            setQuery('')
          }}
        />
      )}
      {modal === 'source' && selected && sourceUrl && (
        <Modal title="Original paper" wide onClose={() => setModal(null)}>
          <div className="reference-info">
            <span>
              <Icon name="file" size={16} />
              {selected.filename}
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
      {modal === 'settings' && selected && (
        <SettingsDialog
          paper={selected}
          onClose={() => setModal(null)}
          onSave={(settings) => updatePaper({ ...selected, settings })}
        />
      )}
      {modal === 'retry' && completed && (
        <Modal
          title="Try this assessment again?"
          onClose={() => setModal(null)}
        >
          <div className="modal-body">
            <p>Start a fresh timed attempt using the current exam settings.</p>
            <p className="muted">
              Starting again replaces your previous attempt and its responses.
            </p>
          </div>
          <footer className="modal-footer">
            <button className="button secondary" onClick={() => setModal(null)}>
              Cancel
            </button>
            <button className="button primary" onClick={() => startExam(true)}>
              Start new attempt
            </button>
          </footer>
        </Modal>
      )}
      {modal === 'review' && selected && (
        <Modal title="Review conversion" onClose={() => setModal(null)}>
          <div className="modal-body">
            <span className="paper-status-pill needs_review">Needs review</span>
            <h3 className="review-paper-title">{selected.title}</h3>
            <p>
              Compare the original PDF with the extracted questions, correct any
              errors, then save the exam.
            </p>
            <div className="upload-explainer">
              <Icon name="info" size={18} />
              <p>
                The conversion worker and question editor are not connected yet.
                No editable questions have been generated from this paper.
              </p>
            </div>
            <p className="muted">
              You can preview your source PDF now, or try the ready-to-practise
              CS101 sample.
            </p>
          </div>
          <footer className="modal-footer">
            <button className="button secondary" onClick={() => setModal(null)}>
              Close
            </button>
            {sourceUrl && (
              <button
                className="button primary"
                onClick={() => setModal('source')}
              >
                View original PDF
              </button>
            )}
          </footer>
        </Modal>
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
                  The planned import worker extracts questions and uses OCR for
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
            <p className="muted">
              This prototype stores PDFs locally and simulates conversion. Start
              the CS101 sample to try the working exam screen.
            </p>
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
