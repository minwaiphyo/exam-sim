import { Icon } from './Icon'
import { solutions } from '../exam/fixtures'
import type { Question, Response } from '../exam/types'

export function QuestionRenderer({
  question,
  response,
  review,
  update,
}: {
  question: Question
  response: Response | undefined
  review: boolean
  update: (patch: Partial<Response>) => void
}) {
  const solution = solutions[question.id]
  const value = response?.value ?? ''
  return (
    <>
      <div className="question-copy">
        {question.context && <p>{question.context}</p>}
        {question.image && (
          <img
            className="question-image"
            src={question.image}
            alt={question.imageAlt}
          />
        )}
        <h2 id="question-prompt">{question.prompt}</h2>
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
                    {choice.id.toUpperCase()}
                  </span>
                  <span className="choice-text">{choice.text}</span>
                  {selected && (
                    <span className="selected-check">
                      <Icon name="check" size={19} />
                    </span>
                  )}
                </label>
                {!selected && !review && (
                  <button
                    className="eliminate-button"
                    aria-label={`${eliminated ? 'Restore' : 'Eliminate'} option ${choice.id.toUpperCase()}`}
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
                : 'Plain text · autosaved on this device'}
            </span>
            <span>{value.length.toLocaleString()} / 10,000 characters</span>
          </div>
        </div>
      )}
      {review && (
        <section className="solution-card" aria-label="Solution">
          <div className="eyebrow">
            {solution.choice
              ? value === solution.choice
                ? 'CORRECT ANSWER'
                : `CORRECT ANSWER: ${solution.choice.toUpperCase()}`
              : 'SAMPLE RESPONSE · NOT AUTO-GRADED'}
          </div>
          <p>{solution.explanation}</p>
          <small>
            Source: ExamSim demo answer key · Question {question.id.slice(1)}
          </small>
        </section>
      )}
    </>
  )
}
