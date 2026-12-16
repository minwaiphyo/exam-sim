import { useState } from 'react'
import type { QuestionBlock } from '../exam/types'
import type { DraftQuestion, ImportIssue, RegionRepair } from '../library/importApi'

type Repair = (id: string, repair: RegionRepair) => Promise<boolean>

export function ImportRegionReview({ issues, questions, busy, onRepair }: {
  issues: ImportIssue[]
  questions: DraftQuestion[]
  busy: boolean
  onRepair: Repair
}) {
  return (
    <section aria-label="Import review issues" className="import-source-review">
      {issues.map((issue) => (
        <RegionReview key={issue.id} issue={issue} questions={questions} busy={busy} onRepair={onRepair} />
      ))}
    </section>
  )
}

function RegionReview({ issue, questions, busy, onRepair }: {
  issue: ImportIssue
  questions: DraftQuestion[]
  busy: boolean
  onRepair: Repair
}) {
  const [editing, setEditing] = useState(false)
  const [addingQuestion, setAddingQuestion] = useState(false)
  const [unsaved, setUnsaved] = useState<Set<string>>(() => new Set())
  const affected = questions.filter((question) => question.sourcePages?.includes(issue.page))
  const hasOtherEdits = (id: string) => unsaved.size > (unsaved.has(id) ? 1 : 0)

  function trackEdits(id: string, changed: boolean) {
    setUnsaved((current) => {
      const next = new Set(current)
      if (changed) next.add(id)
      else next.delete(id)
      return next
    })
  }

  async function repair(correction: RegionRepair) {
    const saved = await onRepair(issue.id, correction)
    if (saved) trackEdits(correction.questionId, false)
    return saved
  }

  return (
    <section className="import-review-region" aria-label={'Page ' + issue.page}>
      <h3>Page {issue.page}</h3>
      <p>{issue.reason.replace(/^This image-only page needs review for /, 'This page needs review for ')}</p>
      {editing ? (
        <div className="import-region-questions">
          {unsaved.size > 0 && <p>Save your corrections before confirming the whole region.</p>}
          {affected.map((question) => (
            <QuestionRepair key={question.id} title={'Question ' + (question.number ?? questions.indexOf(question) + 1)}
              question={question} busy={busy} canResolve={!hasOtherEdits(question.id)}
              onEdit={() => trackEdits(question.id, true)} onSave={repair} />
          ))}
          {(addingQuestion || !affected.length) ? (
            <QuestionRepair title="Missing question" busy={busy} canResolve={!hasOtherEdits('')}
              onEdit={() => trackEdits('', true)} onCancel={affected.length ? () => {
                trackEdits('', false)
                setAddingQuestion(false)
              } : undefined} onSave={async (correction) => {
              const saved = await repair(correction)
              if (saved) setAddingQuestion(false)
              return saved
            }} />
          ) : (
            <button className="button secondary" type="button" disabled={busy} onClick={() => setAddingQuestion(true)}>Add missing question</button>
          )}
        </div>
      ) : (
        <button className="button secondary" type="button" disabled={busy} onClick={() => setEditing(true)}>Repair region</button>
      )}
    </section>
  )
}

function QuestionRepair({ title, question, busy, canResolve, onEdit, onCancel, onSave }: {
  title: string
  question?: DraftQuestion
  busy: boolean
  canResolve: boolean
  onEdit: () => void
  onCancel?: () => void
  onSave: (correction: RegionRepair) => Promise<boolean>
}) {
  const [prompt, setPrompt] = useState(question?.prompt ?? '')
  const [choices, setChoices] = useState(question?.choices?.map((choice) => choice.text).join('\n') ?? '')
  const [blocks, setBlocks] = useState<QuestionBlock[]>(question?.blocks ?? [])
  const [regionComplete, setRegionComplete] = useState(false)
  const [validation, setValidation] = useState('')
  const resolveOnSave = canResolve && regionComplete

  async function save() {
    const options = choices.split('\n').map((choice) => choice.trim()).filter(Boolean)
    const missingPrompt = blocks.length
      ? blocks.some((block) => block.type === 'text' && !block.text?.trim())
      : !prompt.trim()
    if (missingPrompt || options.length === 1 || options.length > 12) {
      setValidation('Enter a verified prompt and either no choices or two to twelve choices.')
      return
    }
    setValidation('')
    const saved = await onSave({ questionId: question?.id ?? '', prompt, choices: options, blocks, regionComplete: resolveOnSave })
    if (saved && !question) {
      setPrompt('')
      setChoices('')
    }
  }

  return (
    <fieldset disabled={busy}>
      <legend>{title}</legend>
      {blocks.length ? blocks.map((block, index) => block.type === 'text' ? (
        <label key={index}>Question/Prompt
          <textarea rows={4} value={block.text ?? ''} onChange={(event) => {
            const text = event.target.value
            onEdit()
            setBlocks((current) => current.map((item, i) => i === index ? { ...item, text } : item))
          }} />
        </label>
      ) : <p key={block.sourceId}>Original {block.type} block will be kept.</p>) : (
        <label>Question/Prompt<textarea rows={4} value={prompt} onChange={(event) => { onEdit(); setPrompt(event.target.value) }} /></label>
      )}
      <label>Answer choices
        <textarea rows={4} placeholder={'One choice per line. Letters are added automatically.\nRed\nBlue\nGreen'}
          value={choices} onChange={(event) => { onEdit(); setChoices(event.target.value) }} />
      </label>
      <label className="import-region-complete"><input type="checkbox" disabled={!canResolve} checked={resolveOnSave} onChange={(event) => setRegionComplete(event.target.checked)} /> All questions and choices in this region are now correct and complete.</label>
      {validation && <p role="alert">{validation}</p>}
      <div className="import-region-actions">
        {onCancel && <button className="button secondary" type="button" onClick={onCancel}>Cancel</button>}
        <button className="button primary" type="button" onClick={() => void save()}>{resolveOnSave ? 'Save and resolve region' : 'Save correction'}</button>
      </div>
    </fieldset>
  )
}
