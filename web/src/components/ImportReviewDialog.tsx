import { useEffect, useState } from 'react'
import { importApi, type DraftQuestion } from '../library/importApi'
import type { Paper } from '../library/types'
import { Modal } from './Modal'

export function ImportReviewDialog({ paper, onClose, onPublished }: {
  paper: Paper
  onClose: () => void
  onPublished: (id: string) => void
}) {
  const [questions, setQuestions] = useState<DraftQuestion[]>([])
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    importApi.draft(paper.id, controller.signal).then(setQuestions).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'The draft could not be loaded.')
    })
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

  return (
    <Modal title="Review conversion" wide onClose={() => { if (!busy) onClose() }}>
      <form onSubmit={(event) => { event.preventDefault(); void save(true) }}>
        <div className="modal-body import-editor">
          <div>
            <h3>{paper.title}</h3>
            {paper.sourceUrl && <a href={paper.sourceUrl} target="_blank" rel="noreferrer">Open original PDF</a>}
          </div>
          {!questions.length && !error && <p role="status">Loading extracted questions…</p>}
          {questions.map((question, index) => (
            <fieldset key={question.id} disabled={busy}>
              <legend>Question {index + 1}</legend>
              <label>Prompt
                <textarea required rows={3} value={question.prompt} onChange={(event) => {
                  const prompt = event.target.value
                  edit(question.id, (current) => ({ ...current, prompt }))
                }} />
              </label>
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
                  <label className="import-correct">
                    <input type="checkbox" checked={choice.correct} onChange={(event) => {
                      const correct = event.target.checked
                      edit(question.id, (current) => ({
                        ...current, choices: current.choices?.map((item) => ({
                          ...item, correct: item.id === choice.id && correct,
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
        <footer className="modal-footer">
          <button className="button secondary" type="button" disabled={busy || !questions.length} onClick={() => void save(false)}>Save draft</button>
          <button className="button primary" type="submit" disabled={busy || !questions.length}>Publish for practice</button>
        </footer>
      </form>
    </Modal>
  )
}
