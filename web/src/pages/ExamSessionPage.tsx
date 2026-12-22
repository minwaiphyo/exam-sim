import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
} from 'react'
import { isCorrectAnswer, isMultipleSelect } from '../exam/choices'
import { Icon } from '../components/Icon'
import { Brand } from '../components/Brand'
import { Modal } from '../components/Modal'
import { QuestionRenderer } from '../components/QuestionRenderer'
import { ToolKit, formatTime } from '../components/ToolKit'
import { exam, questions as demoQuestions, solutions as demoSolutions } from '../exam/fixtures'
import { useServerExamSession } from '../exam/useServerExamSession'
import type { Solution } from '../exam/attemptApi'
import type { ExamSettings, Question } from '../exam/types'
import { useExamSession } from '../exam/useExamSession'

type Filter = 'all' | 'unanswered' | 'flagged'
const PdfReference = lazy(() => import('../components/PdfReference'))

function DemoSettings({
  initial,
  onStart,
  onClose,
}: {
  initial: ExamSettings
  onStart: (settings: ExamSettings) => void
  onClose: () => void
}) {
  const [settings, setSettings] = useState(initial)
  return (
    <Modal title="Start a new practice attempt" onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          onStart(settings)
        }}
      >
        <div className="modal-body">
          <p className="muted">
            This replaces the current demo attempt and its responses.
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
              <option value={1}>1 minute · quick timer check</option>
              <option value={30}>30 minutes</option>
              <option value={60}>60 minutes</option>
              <option value={90}>90 minutes</option>
            </select>
          </label>
          <label className="setting-toggle">
            <input
              type="checkbox"
              checked={settings.backwardNavigation}
              onChange={(event) =>
                setSettings({
                  ...settings,
                  backwardNavigation: event.target.checked,
                })
              }
            />
            <span>
              <strong>Allow backward navigation</strong>
              <small>Revisit questions and use the question list.</small>
            </span>
          </label>
          <label className="setting-toggle">
            <input
              type="checkbox"
              checked={settings.basicCalculator}
              onChange={(event) =>
                setSettings({
                  ...settings,
                  basicCalculator: event.target.checked,
                })
              }
            />
            <span>
              <strong>Enable basic calculator</strong>
              <small>Available in the Tool Kit.</small>
            </span>
          </label>
          <label className="setting-toggle">
            <input
              type="checkbox"
              checked={settings.referenceSheet}
              onChange={(event) =>
                setSettings({
                  ...settings,
                  referenceSheet: event.target.checked,
                })
              }
            />
            <span>
              <strong>Include reference sheet</strong>
              <small>One read-only PDF for the assessment.</small>
            </span>
          </label>
        </div>
        <footer className="modal-footer">
          <button type="button" className="button secondary" onClick={onClose}>
            Cancel
          </button>
          <button className="button primary" type="submit">
            Start new attempt
          </button>
        </footer>
      </form>
    </Modal>
  )
}

export function ExamSessionPage() {
  const id = new URLSearchParams(window.location.search).get('attempt')
  return id ? <ServerExam key={id} id={id} /> : <PreviewExam />
}

function PreviewExam() {
  const session = useExamSession()
  const solutions = Object.fromEntries(Object.entries(demoSolutions).map(([id, solution]) => [id, {
    correctChoiceIds: solution.choice ? [solution.choice] : [], explanation: solution.explanation,
  }]))
  return <ExamPlayer session={session} questions={demoQuestions} solutions={solutions} title={exam.title} reference={exam.referenceUrl} preview />
}

function ServerExam({ id }: { id: string }) {
  const session = useServerExamSession(id)
  const solutions = Object.fromEntries(session.player?.questions.flatMap((question) =>
    question.solution ? [[question.id, question.solution]] : [],
  ) ?? [])
  return <ExamPlayer session={session} questions={session.player?.questions ?? []} solutions={solutions}
    title={session.player?.title ?? 'Practice assessment'} reference={session.player?.referenceSheetUrl} />
}

type Session = Omit<ReturnType<typeof useExamSession>, 'navigate' | 'restart' | 'sync'> & {
  navigate: (index: number) => boolean | Promise<boolean>
  restart: (settings: ExamSettings) => boolean | Promise<boolean>
  resolveConflict?: (keepLocal: boolean) => void
}

function ExamPlayer({ session, questions, solutions, title, reference, preview = false }: {
  session: Session
  questions: Question[]
  solutions: Record<string, Solution>
  title: string
  reference?: string | null
  preview?: boolean
}) {
  const [toolkitOpen, setToolkitOpen] = useState(true)
  const [menuOpen, setMenuOpen] = useState(false)
  const [filterOpen, setFilterOpen] = useState(false)
  const [filter, setFilter] = useState<Filter>('all')
  const [textSize, setTextSize] = useState(17)
  const [modal, setModal] = useState<
    'submit' | 'reference' | 'settings' | 'forward' | null
  >(null)
  const [submitting, setSubmitting] = useState(false)
  const content = useRef<HTMLElement>(null)
  const currentIndex = session.snapshot?.attempt.currentIndex
  useEffect(() => {
    content.current?.scrollTo(0, 0)
  }, [currentIndex])
  useEffect(() => {
    if (!menuOpen && !filterOpen) return
    const close = (event: PointerEvent) => {
      if (!(event.target as HTMLElement).closest('[data-popover]')) {
        setMenuOpen(false)
        setFilterOpen(false)
      }
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMenuOpen(false)
        setFilterOpen(false)
      }
    }
    window.addEventListener('pointerdown', close)
    window.addEventListener('keydown', escape)
    return () => {
      window.removeEventListener('pointerdown', close)
      window.removeEventListener('keydown', escape)
    }
  }, [menuOpen, filterOpen])
  if (!session.snapshot || !questions.length)
    return (
      <main className="loading-screen">
        <h1>ExamSim</h1>
        <p role={session.error ? 'alert' : 'status'}>
          {session.error || 'Preparing your practice assessment…'}
        </p>
      </main>
    )
  const { attempt, responses, pendingCount } = session.snapshot
  const review = attempt.status === 'submitted'
  const question = questions[attempt.currentIndex]
  const response = responses[question.id]
  const remaining = review
    ? 0
    : Math.min(
        attempt.settings.durationMinutes * 60,
        Math.max(0, (attempt.deadlineAt - session.now) / 1000),
      )
  const answered = questions.filter((q) => responses[q.id]?.value.trim()).length
  const flagged = questions.filter((q) => responses[q.id]?.flagged).length
  const freeNavigation = review || attempt.settings.backwardNavigation
  const visibleQuestions = questions.filter(
    (q) =>
      filter === 'all' ||
      (filter === 'unanswered'
        ? !responses[q.id]?.value.trim()
        : responses[q.id]?.flagged),
  )
  const mcqs = questions.filter((q) => q.type === 'multiple_choice' && solutions[q.id]?.correctChoiceIds.length)
  const correct = mcqs.filter(
    (q) => isCorrectAnswer(q, solutions[q.id].correctChoiceIds, attempt.answers[q.id]?.value),
  ).length
  const navigationBlocked =
    !freeNavigation && (!session.online || pendingCount > 0)
  const saveLabel = review
    ? 'Submitted · read only'
    : session.error
      ? 'Unable to save'
      : !session.online
        ? pendingCount
          ? 'Saved on this device · waiting to sync'
          : 'Offline · responses stored on this device'
        : pendingCount
          ? session.saving
            ? 'Saving responses…'
            : 'Saved on this device · sync pending'
          : attempt.savedAt
            ? preview ? 'Saved to demo · this browser only' : 'Responses saved'
            : preview ? 'Responses save automatically · demo' : 'Responses save automatically'
  const goNext = () => {
    if (attempt.currentIndex === questions.length - 1) {
      setModal('submit')
      return
    }
    if (!freeNavigation) setModal('forward')
    else session.navigate(attempt.currentIndex + 1)
  }
  return (
    <div className={`exam-app ${toolkitOpen ? 'with-toolkit' : ''}`}>
      <header className="exam-header">
        <Brand />
        <div
          className={`header-timer ${remaining <= 300 && !review ? 'time-warning' : ''}`}
        >
          <Icon name="clock" size={19} />
          <div>
            <span>{review ? 'ASSESSMENT COMPLETE' : 'TIME REMAINING'}</span>
            <strong data-testid="exam-timer">
              {review ? 'Submitted' : formatTime(remaining)}
            </strong>
          </div>
        </div>
        <div className="controls-wrap" data-popover>
          <button
            className={`header-control ${menuOpen ? 'active' : ''}`}
            aria-expanded={menuOpen}
            aria-controls="exam-controls"
            onClick={() => setMenuOpen(!menuOpen)}
          >
            Exam Controls <Icon name="chevronDown" size={16} />
          </button>
          {menuOpen && (
            <div className="controls-menu" id="exam-controls">
              {attempt.settings.referenceSheet && reference && (
                <button
                  onClick={() => {
                    setModal('reference')
                    setMenuOpen(false)
                  }}
                >
                  <Icon name="file" size={18} />
                  Exam attachments<span className="count-badge">1</span>
                </button>
              )}
              {!review && (
                <button
                  onClick={() => {
                    setModal('submit')
                    setMenuOpen(false)
                  }}
                >
                  <Icon name="check" size={18} />
                  Submit exam
                </button>
              )}
              {(preview || review) && (
                <button onClick={() => {
                  setMenuOpen(false)
                  if (preview) setModal('settings')
                  else void session.restart(attempt.settings)
                }}>
                  <Icon name="reset" size={18} />
                  {preview ? 'New demo attempt' : 'Start a new attempt'}
                </button>
              )}
              <a className="return-dashboard" href="/">
                Return to dashboard <Icon name="chevronRight" size={15} />
              </a>
            </div>
          )}
        </div>
        <button
          className={`header-control toolkit-toggle ${toolkitOpen ? 'active' : ''}`}
          aria-expanded={toolkitOpen}
          onClick={() => setToolkitOpen(!toolkitOpen)}
        >
          Tool Kit <span className="three-dots">⋮</span>
        </button>
      </header>

      <nav className="question-rail" aria-label="Question navigation">
        <div className="filter-wrap" data-popover>
          <button
            className={`filter-button ${filter !== 'all' ? 'filtered' : ''}`}
            aria-label="Filter questions"
            aria-expanded={filterOpen}
            onClick={() => setFilterOpen(!filterOpen)}
          >
            <Icon name="filter" size={15} />
            <span>Filter</span>
          </button>
          {filterOpen && (
            <div className="filter-menu">
              {(['all', 'unanswered', 'flagged'] as const).map((item) => (
                <button
                  key={item}
                  aria-pressed={filter === item}
                  onClick={() => {
                    setFilter(item)
                    setFilterOpen(false)
                  }}
                >
                  {item === 'all'
                    ? 'All questions'
                    : item === 'unanswered'
                      ? 'Unanswered'
                      : 'Flagged'}
                  {filter === item && <Icon name="check" size={16} />}
                </button>
              ))}
            </div>
          )}
        </div>
        <div className="rail-arrow" aria-hidden="true">
          <Icon name="chevronUp" size={16} />
        </div>
        <div className="question-numbers">
          {visibleQuestions.map((q) => {
            const index = questions.indexOf(q)
            const isAnswered = Boolean(responses[q.id]?.value.trim())
            return (
              <button
                key={q.id}
                className={`question-number ${index === attempt.currentIndex ? 'current' : ''} ${isAnswered ? 'answered' : ''}`}
                aria-label={`Question ${index + 1}${isAnswered ? ', answered' : ', unanswered'}${responses[q.id]?.flagged ? ', flagged' : ''}`}
                aria-current={
                  index === attempt.currentIndex ? 'step' : undefined
                }
                disabled={!freeNavigation && index !== attempt.currentIndex}
                onClick={() => {
                  session.navigate(index)
                  setFilterOpen(false)
                }}
              >
                <span>{index + 1}</span>
                {responses[q.id]?.flagged && (
                  <span className="rail-flag">
                    <Icon name="flag" size={10} />
                  </span>
                )}
              </button>
            )
          })}
          {!visibleQuestions.length && (
            <span className="no-questions">None</span>
          )}
        </div>
        <div className="rail-arrow" aria-hidden="true">
          <Icon name="chevronDown" size={16} />
        </div>
        <div className="rail-legend">
          <span className="legend-dot" />
          <small>Answered</small>
        </div>
      </nav>

      <main
        ref={content}
        className="exam-content"
        id="main-content"
        style={{ '--question-font-size': `${textSize}px` } as CSSProperties}
      >
        <div className="practice-notice">
          <span className="practice-badge">Practice assessment</span>
          <span>{title}</span>
          <span className="notice-spacer" />
          <Icon name="info" size={15} />
          {preview && <span>Mock data</span>}
        </div>
        {session.error && (
          <div className="error-banner" role="alert">
            {session.error}
            {session.resolveConflict && (
              <div>
                <button className="button secondary" onClick={() => session.resolveConflict?.(false)}>Use server response</button>
                <button className="button secondary" onClick={() => session.resolveConflict?.(true)}>Keep this response</button>
              </div>
            )}
          </div>
        )}
        {!session.online && !review && (
          <div className="offline-banner" role="status">
            <Icon name="wifi" size={18} />
            <span>
              You’re offline. Responses stay on this device and sync if you
              reconnect before time runs out.
              {!freeNavigation &&
                ' Forward navigation is paused until you reconnect.'}
            </span>
          </div>
        )}
        {review && (
          <section className="review-banner">
            <span className="review-check">
              <Icon name="check" size={23} />
            </span>
            <div>
              <h1>
                {attempt.submissionReason === 'timeout'
                  ? 'Time is up. Your attempt has ended.'
                  : 'Your practice attempt is complete.'}
              </h1>
              <p>
                {answered} of {questions.length} answered{mcqs.length > 0 && ` · MCQ score ${correct}/${mcqs.length}`} · Short responses are not auto-graded.
              </p>
              <small>
                {attempt.submissionReason === 'timeout'
                  ? 'Only responses synced before the deadline are included. '
                  : ''}
                Select a question to review your response.
              </small>
            </div>
          </section>
        )}
        <div className="question-topline">
          <h1>
            Question {attempt.currentIndex + 1}
            <span className="question-total"> of {questions.length}</span>
          </h1>
          <button
            className={`flag-button ${response?.flagged ? 'is-flagged' : ''}`}
            disabled={review}
            aria-pressed={Boolean(response?.flagged)}
            onClick={() =>
              session.update(question.id, { flagged: !response?.flagged })
            }
          >
            <Icon name="flag" size={15} />
            {response?.flagged ? 'Flagged' : 'Flag question'}
          </button>
          <span className="question-type">
            {question.type === 'multiple_choice'
              ? isMultipleSelect(question) ? 'Multiple choice · select all that apply' : 'Multiple choice'
              : 'Short answer'}
          </span>
        </div>
        <div className="topic-label">{question.topic}</div>
        <QuestionRenderer
          key={`${attempt.id}-${question.id}`}
          question={question}
          attemptId={attempt.id}
          solution={solutions[question.id]}
          response={response}
          review={review}
          update={(patch) => {
            if (!submitting) session.update(question.id, patch)
          }}
        />
        {review ? (
          <p className="question-footnote">
            <Icon name="clock" size={15} />
            Time on this question:{' '}
            {Math.round(attempt.secondsByQuestion[question.id] ?? 0)} seconds
          </p>
        ) : (
          <p className="question-footnote">
            <Icon name="info" size={16} />
            {freeNavigation
              ? 'You can return to this question at any time before submitting.'
              : 'Forward-only assessment. Once you continue, you cannot return to this question.'}
          </p>
        )}
      </main>

      {toolkitOpen && (
        <ToolKit
          settings={attempt.settings}
          textSize={textSize}
          setTextSize={setTextSize}
          onReference={() => setModal('reference')}
          onClose={() => setToolkitOpen(false)}
        />
      )}

      <footer className="exam-footer">
        <div className="footer-progress">
          <strong>
            {attempt.currentIndex + 1} <span>of</span> {questions.length}{' '}
            questions
          </strong>
          <span className="answered-summary">
            {answered} answered{flagged > 0 ? ` · ${flagged} flagged` : ''}
          </span>
        </div>
        <div
          className={`save-status ${!session.online || pendingCount ? 'pending' : ''}`}
          role="status"
        >
          <span className="status-dot" />
          {saveLabel}
        </div>
        <div className="footer-navigation">
          <button
            className="button previous"
            disabled={
              attempt.currentIndex === 0 || !freeNavigation || submitting
            }
            onClick={() => session.navigate(attempt.currentIndex - 1)}
          >
            <Icon name="chevronLeft" size={17} />
            Previous
          </button>
          <button
            className="button primary next"
            disabled={
              submitting ||
              (review && attempt.currentIndex === questions.length - 1) ||
              (!review && navigationBlocked)
            }
            onClick={goNext}
          >
            {attempt.currentIndex === questions.length - 1 && !review
              ? 'Finish exam'
              : 'Next'}
            <Icon name="chevronRight" size={17} />
          </button>
        </div>
      </footer>

      {modal === 'settings' && (
        <DemoSettings
          initial={attempt.settings}
          onClose={() => setModal(null)}
          onStart={async (settings) => {
            if (await session.restart(settings)) {
              setModal(null)
              setFilter('all')
              setToolkitOpen(true)
            }
          }}
        />
      )}
      {modal === 'reference' && reference && (
        <Modal title="Exam attachment" wide onClose={() => setModal(null)}>
          <div className="reference-info">
            <span>
              <Icon name="file" size={17} />
              Reference sheet
            </span>
            <span>
              <Icon name="clock" size={16} />
              {review ? 'Review mode' : formatTime(remaining)}
            </span>
          </div>
          <Suspense
            fallback={<p className="pdf-message">Loading reference viewer…</p>}
          >
            <PdfReference url={reference} />
          </Suspense>
          <div className="reference-fallback">
            <a href={reference} target="_blank" rel="noreferrer">
              Open PDF in a new tab
            </a>
            <span>The exam timer continues while viewing this sheet.</span>
          </div>
        </Modal>
      )}
      {modal === 'forward' && (
        <Modal
          title="Continue to the next question?"
          onClose={() => setModal(null)}
        >
          <div className="modal-body">
            <p>
              This is a forward-only assessment. You will not be able to return
              to Question {attempt.currentIndex + 1}.
            </p>
            {!response?.value.trim() && (
              <p className="warning-text">
                You have not answered this question.
              </p>
            )}
          </div>
          <footer className="modal-footer">
            <button className="button secondary" onClick={() => setModal(null)}>
              Stay here
            </button>
            <button
              className="button primary"
              onClick={async () => {
                if (await session.navigate(attempt.currentIndex + 1)) setModal(null)
              }}
            >
              Continue
            </button>
          </footer>
        </Modal>
      )}
      {modal === 'submit' && !review && (
        <Modal
          title="Submit your assessment?"
          onClose={() => {
            if (!submitting) setModal(null)
          }}
        >
          <div className="modal-body">
            <p>
              You have answered{' '}
              <strong>
                {answered} of {questions.length}
              </strong>{' '}
              questions.
            </p>
            {answered < questions.length && (
              <div className="submit-warning">
                <Icon name="info" size={20} />
                <span>
                  {questions.length - answered} questions remain unanswered. You
                  can still submit.
                </span>
              </div>
            )}
            <p className="muted">
              After submitting, your responses become read-only and you can
              review the available solutions.
            </p>
            {!session.online && (
              <p className="warning-text">
                Reconnect before submitting. Your responses remain on this
                device.
              </p>
            )}
            {session.error && (
              <p role="alert" className="warning-text">
                {session.error}
              </p>
            )}
          </div>
          <footer className="modal-footer">
            <button
              className="button secondary"
              disabled={submitting}
              onClick={() => setModal(null)}
            >
              Return to exam
            </button>
            <button
              className="button primary"
              disabled={submitting || !session.online}
              onClick={async () => {
                setSubmitting(true)
                if (await session.submit()) setModal(null)
                setSubmitting(false)
              }}
            >
              {submitting ? 'Submitting…' : 'Submit assessment'}
            </button>
          </footer>
        </Modal>
      )}
      {modal === 'submit' && review && (
        <Modal title="Assessment ended" onClose={() => setModal(null)}>
          <div className="modal-body">
            <p>
              The deadline has passed. Review the responses saved before expiry.
            </p>
          </div>
          <footer className="modal-footer">
            <button className="button primary" onClick={() => setModal(null)}>
              Review responses
            </button>
          </footer>
        </Modal>
      )}
    </div>
  )
}
