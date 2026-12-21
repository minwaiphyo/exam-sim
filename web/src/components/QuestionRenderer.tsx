import { Icon } from './Icon'
import { RichText } from './RichText'
import { SourceCrop } from './SourceCrop'
import type { Solution } from '../exam/attemptApi'
import type { Question, Response } from '../exam/types'

export function QuestionRenderer({
  question,
  attemptId,
  solution,
  response,
  review,
  update,
}: {
  question: Question
  attemptId?: string
  solution?: Solution
  response: Response | undefined
  review: boolean
  update: (patch: Partial<Response>) => void
}) {
  const correctOptions = question.choices?.filter((choice) => solution?.correctChoiceIds.includes(choice.id)) ?? []
  const value = response?.value ?? ''
  return (
    <>
      <div className="question-copy">
        {question.context && <p><RichText text={question.context} /></p>}
        {question.image && (
          <img
            className="question-image"
            src={question.image}
            alt={question.imageAlt}
          />
        )}
        {question.blocks?.length && attemptId ? (
          <div id="question-prompt">
            {question.blocks.map((block, index) => block.type === 'text' ? (
              <p key={index} style={{ whiteSpace: 'pre-wrap' }}><RichText text={block.text ?? ''} /></p>
            ) : (
              <SourceCrop key={block.sourceId} type={block.type}
                src={'/api/attempts/' + attemptId + '/crops/' + block.sourceId} />
            ))}
          </div>
        ) : <h2 id="question-prompt"><RichText text={question.prompt} /></h2>}
      </div>
      {question.type === 'multiple_choice' ? (
        <fieldset className="answer-list" disabled={review}>
          <legend>
            {review ? 'Your submitted answer' : 'Select one answer.'}
          </legend>
          {question.choices!.map((choice) => {
            const selected = value === choice.id
            const eliminated = response?.eliminated.includes(choice.id)
            return (
              <div
                key={choice.id}
                className={`answer-option ${selected ? 'selected' : ''} ${eliminated ? 'eliminated' : ''}`}
              >
                <label>
                  <input
                    type="radio"
                    name={question.id}
                    value={choice.id}
                    checked={selected}
                    onChange={() =>
                      update({
                        value: choice.id,
                        eliminated:
                          response?.eliminated.filter(
                            (id) => id !== choice.id,
                          ) ?? [],
                      })
                    }
                  />
                  <span className="choice-letter">
                    {(choice.label ?? choice.id.toUpperCase())}
                  </span>
                  <span className="choice-text"><RichText text={choice.text} /></span>
                  {selected && (
                    <span className="selected-check">
                      <Icon name="check" size={19} />
                    </span>
                  )}
                </label>
                {!selected && !review && (
                  <button
                    className="eliminate-button"
                    aria-label={`${eliminated ? 'Restore' : 'Eliminate'} option ${(choice.label ?? choice.id.toUpperCase())}`}
                    aria-pressed={Boolean(eliminated)}
                    onClick={() =>
                      update({
                        eliminated: eliminated
                          ? response!.eliminated.filter(
                              (id) => id !== choice.id,
                            )
                          : [...(response?.eliminated ?? []), choice.id],
                      })
                    }
                  >
                    <Icon name="eyeOff" size={18} />
                  </button>
                )}
              </div>
            )
          })}
          {!review && value && (
            <button
              className="text-button clear-answer"
              onClick={() => update({ value: '' })}
            >
              Clear selection
            </button>
          )}
          {review && !value && (
            <p className="unanswered-message">No answer submitted.</p>
          )}
        </fieldset>
      ) : (
        <div className="short-answer">
          <label htmlFor="typed-answer">
            {review ? 'Your submitted response' : 'Your response'}
          </label>
          <textarea
            id="typed-answer"
            value={value}
            readOnly={review}
            maxLength={10000}
            placeholder={
              review ? 'No answer submitted.' : 'Type your answer here…'
            }
            onChange={(event) => update({ value: event.target.value })}
          />
          <div className="answer-meta">
            <span>
              {review
                ? 'Read-only response'
                : 'Plain text · autosaved'}
            </span>
            <span>{value.length.toLocaleString()} / 10,000 characters</span>
          </div>
        </div>
      )}
      {review && (
        <section className="solution-card" aria-label="Solution">
          <div className="eyebrow">
            {correctOptions.length
              ? `CORRECT ANSWER: ${correctOptions.map((choice) => choice.label ?? choice.id.toUpperCase()).join(', ')}`
              : solution?.modelAnswer || solution?.explanation ? 'SAMPLE RESPONSE' : 'ANSWER KEY UNAVAILABLE'}
          </div>
          {solution?.modelAnswer && <p><RichText text={solution.modelAnswer} /></p>}
          {solution?.explanation && <p style={{ whiteSpace: 'pre-wrap' }}><RichText text={solution.explanation} /></p>}
        </section>
      )}
    </>
  )
}
