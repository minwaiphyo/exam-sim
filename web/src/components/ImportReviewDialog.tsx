import { useEffect, useState } from 'react'
import { SourceCrop } from './SourceCrop'
import { importApi, type DraftQuestion, type ImportIssue, type RegionRepair } from '../library/importApi'
import { ImportRegionReview } from './ImportRegionReview'
import type { Paper } from '../library/types'
import { Modal } from './Modal'

export function ImportReviewDialog({ paper, onClose, onPublished }: {
  paper: Paper
  onClose: () => void
  onPublished: (id: string) => void
}) {
  const [questions, setQuestions] = useState<DraftQuestion[]>([])
  const [busy, setBusy] = useState(false)
  const [issues, setIssues] = useState<ImportIssue[]>([])
  const [loading, setLoading] = useState(true)
  const [showIssues, setShowIssues] = useState(false)
  const blockingIssues = issues.filter((issue) => issue.severity === 'critical' && !issue.resolved)
  const blocked = blockingIssues.length > 0
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    Promise.all([importApi.draft(paper.id, controller.signal), importApi.issues(paper.id, controller.signal)])
      .then(([draft, review]) => { setQuestions(draft); setIssues(review) })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'The draft could not be loaded.')
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [paper.id])

  const edit = (id: string, update: (question: DraftQuestion) => DraftQuestion) => {
    setQuestions((current) => current.map((question) => question.id === id ? update(question) : question))
    setMessage('')
  }

  const save = async (publish: boolean) => {
    setBusy(true)
    setError('')
    setMessage('')
    try {
      await importApi.save(paper.id, questions)
      if (publish) onPublished((await importApi.publish(paper.id)).id)
      else setMessage('Draft saved.')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'The draft could not be saved.')
    } finally {
      setBusy(false)
    }
  }

  const repair = async (issueId: string, correction: RegionRepair) => {
    setBusy(true)
    setError('')
    setMessage('')
    try {
      if (questions.length) await importApi.save(paper.id, questions)
      await importApi.resolveRegion(paper.id, issueId, correction)
      const [draft, review] = await Promise.all([
        importApi.draft(paper.id), importApi.issues(paper.id),
      ])
      setQuestions(draft)
      setIssues(review)
      if (!review.some((issue) => issue.severity === 'critical' && !issue.resolved)) {
        setShowIssues(false)
      }
      setMessage('Source correction saved.')
      return true
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'The correction could not be saved.')
      return false
    } finally {
      setBusy(false)
    }
  }

  if (showIssues && blocked) {
    const backToDraft = () => {
      if (!busy) {
        setShowIssues(false)
        setError('')
      }
    }
    return (
      <Modal key="issues" title="Resolve issues" wide onClose={backToDraft}>
        <div className="modal-body import-editor">
          <p>Resolve these source regions before publishing your paper.</p>
          <ImportRegionReview issues={blockingIssues} questions={questions} busy={busy} onRepair={repair} />
          {error && <p className="upload-error" role="alert">{error}</p>}
          {message && <p role="status">{message}</p>}
        </div>
        <footer className="modal-footer">
          <button className="button secondary" type="button" disabled={busy} onClick={backToDraft}>Back to draft</button>
        </footer>
      </Modal>
    )
  }

  return (
    <Modal key="draft" title="Review conversion" wide onClose={() => { if (!busy) onClose() }}>
      <form onSubmit={(event) => { event.preventDefault(); if (!loading && !busy && !blocked && questions.length) void save(true) }}>
        <div className="modal-body import-editor">
          <div>
            <h3>{paper.title}</h3>
            {paper.sourceUrl && <a href={paper.sourceUrl} target="_blank" rel="noreferrer">Open original PDF</a>}
          </div>
          {loading && !error && <p role="status">Loading extracted questions…</p>}
          {questions.map((question, index) => (
            <fieldset key={question.id} disabled={busy}>
              <legend>Question {question.number ?? index + 1}</legend>
              {question.blocks?.length ? question.blocks.map((block, blockIndex) => block.type === 'text' ? (
                <label key={blockIndex}>Prompt text
                  <textarea required rows={3} value={block.text ?? ''} onChange={(event) => {
                    const text = event.target.value
                    edit(question.id, (current) => ({
                      ...current,
                      blocks: current.blocks?.map((item, i) => i === blockIndex ? { ...item, text } : item),
                    }))
                  }} />
                </label>
              ) : (
                <SourceCrop key={block.sourceId} block={block}
                  src={'/api/imports/' + paper.id + '/crops/' + block.sourceId} />
              )) : <label>Prompt
                <textarea required rows={3} value={question.prompt} onChange={(event) => {
                  const prompt = event.target.value
                  edit(question.id, (current) => ({ ...current, prompt }))
                }} />
              </label>}
              {question.type === 'multiple_choice' && (
                <label className="import-selection">
                  <input type="checkbox" checked={question.selection === 'multiple'} onChange={(event) => {
                    const multiple = event.target.checked
                    edit(question.id, (current) => {
                      // Back to one answer: keep the first option marked correct.
                      const first = current.choices?.find((item) => item.correct)?.id
                      return {
                        ...current,
                        selection: multiple ? 'multiple' : '',
                        choices: multiple ? current.choices : current.choices?.map((item) => ({ ...item, correct: item.id === first })) ?? null,
                      }
                    })
                  }} />
                  Students can select several options
                </label>
              )}
              {question.choices?.map((choice) => (
                <div key={choice.id} className="import-choice">
                  <label>Option {choice.label}
                    <input required value={choice.text} onChange={(event) => {
                      const text = event.target.value
                      edit(question.id, (current) => ({
                        ...current, choices: current.choices?.map((item) => item.id === choice.id ? { ...item, text } : item) ?? null,
                      }))
                    }} />
                  </label>
                  {choice.blocks?.filter((block) => block.type !== 'text').map((block) => (
                    <SourceCrop key={block.sourceId} block={block} layout="inline"
                      src={'/api/imports/' + paper.id + '/crops/' + block.sourceId} />
                  ))}
                  <label className="import-correct">
                    <input type="checkbox" checked={choice.correct} onChange={(event) => {
                      const correct = event.target.checked
                      edit(question.id, (current) => ({
                        ...current, choices: current.choices?.map((item) => ({
                          // Several answers may be correct only in multiple-select mode.
                          ...item, correct: item.id === choice.id ? correct : current.selection === 'multiple' && item.correct,
                        })) ?? null,
                      }))
                    }} />
                    Correct
                  </label>
                </div>
              ))}
              {question.type === 'short_answer' && (
                <label>Model answer
                  <textarea rows={2} value={question.modelAnswer} onChange={(event) => {
                    const modelAnswer = event.target.value
                    edit(question.id, (current) => ({ ...current, modelAnswer }))
                  }} />
                </label>
              )}
            </fieldset>
          ))}
          {error && <p className="upload-error" role="alert">{error}</p>}
          {message && <p role="status">{message}</p>}
        </div>
        <footer className="modal-footer import-review-footer">
          {blocked && <button className="button secondary import-resolve-button" type="button" disabled={busy} onClick={() => { setMessage(''); setError(''); setShowIssues(true) }}>Resolve issues</button>}
          <button className="button secondary" type="button" disabled={busy || !questions.length} onClick={() => void save(false)}>Save draft</button>
          <button className="button primary" type="submit" disabled={loading || busy || blocked || !questions.length}>Publish for practice</button>
        </footer>
      </form>
    </Modal>
  )
}
