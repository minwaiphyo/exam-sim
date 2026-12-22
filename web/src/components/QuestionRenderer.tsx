import { Icon } from './Icon'
import { RichText } from './RichText'
import { SourceCrop, isSymbol } from './SourceCrop'
import { isMultipleSelect, selectedIds, toggleChoice } from '../exam/choices'
import type { Solution } from '../exam/attemptApi'
import type { Question, QuestionBlock, Response } from '../exam/types'

// paragraphs groups a question's blocks for display: a small pasted symbol
// joins the text around it in one paragraph, and other pictures stand alone.
function paragraphs(blocks: QuestionBlock[]) {
  const groups: QuestionBlock[][] = []
  let joinNext = false
  for (const block of blocks) {
    const current = groups[groups.length - 1]
    if (isSymbol(block)) {
      if (current && current.every((item) => item.type === 'text' || isSymbol(item))) current.push(block)
      else groups.push([block])
      joinNext = true
    } else if (block.type === 'text' && joinNext && current) {
      current.push(block)
      joinNext = false
    } else {
      groups.push([block])
      joinNext = false
    }
  }
  return groups
}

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
  const multiple = isMultipleSelect(question)
  const chosen = selectedIds(value)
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
            {paragraphs(question.blocks).map((group, index) => group.length === 1 && group[0].type !== 'text' && !isSymbol(group[0]) ? (
              <SourceCrop key={index} block={group[0]}
                src={'/api/attempts/' + attemptId + '/crops/' + group[0].sourceId} />
            ) : (
              <p key={index} style={{ whiteSpace: 'pre-wrap' }}>
                {group.map((block, i) => block.type === 'text' ? (
                  <span key={i}>{i > 0 ? ' ' : ''}<RichText text={block.text ?? ''} />{i < group.length - 1 ? ' ' : ''}</span>
                ) : (
                  <SourceCrop key={i} block={block} layout="symbol"
                    src={'/api/attempts/' + attemptId + '/crops/' + block.sourceId} />
                ))}
              </p>
            ))}
          </div>
        ) : <h2 id="question-prompt"><RichText text={question.prompt} /></h2>}
      </div>
      {question.type === 'multiple_choice' ? (
        <fieldset className="answer-list" disabled={review}>
          <legend>
            {review
              ? multiple ? 'Your submitted answers' : 'Your submitted answer'
              : multiple ? 'Select all that apply.' : 'Select one answer.'}
          </legend>
          {question.choices!.map((choice) => {
            const selected = multiple ? chosen.includes(choice.id) : value === choice.id
            const eliminated = response?.eliminated.includes(choice.id)
            // In review: right picks, right options not picked, and wrong picks.
            const marking = review && solution?.correctChoiceIds.length
              ? solution.correctChoiceIds.includes(choice.id) ? selected ? 'is-correct' : 'is-missed' : selected ? 'is-incorrect' : ''
              : ''
            const markLabel = { 'is-correct': 'Correct', 'is-missed': multiple ? 'Missed' : 'Correct answer', 'is-incorrect': 'Not correct', '': '' }[marking]
            return (
              <div
                key={choice.id}
                className={`answer-option ${multiple ? 'multiple' : ''} ${selected ? 'selected' : ''} ${eliminated ? 'eliminated' : ''} ${marking}`}
              >
                <label>
                  <input
                    type={multiple ? 'checkbox' : 'radio'}
                    name={question.id}
                    value={choice.id}
                    checked={selected}
                    onChange={() =>
                      update({
                        value: multiple ? toggleChoice(question, value, choice.id) : choice.id,
                        eliminated:
                          response?.eliminated.filter(
                            (id) => id !== choice.id,
                          ) ?? [],
                      })
                    }
                  />
                  {multiple && (
                    <span className="choice-box" aria-hidden="true">
                      {selected && <Icon name="check" size={14} />}
                    </span>
                  )}
                  <span className="choice-letter">
                    {(choice.label ?? choice.id.toUpperCase())}
                  </span>
                  <span className="choice-text">
                    {attemptId && choice.blocks?.some((block) => block.type === 'text') ? (
                      // The option's picture sits between its words, as printed.
                      choice.blocks.map((block, i) => block.type === 'text' ? (
                        <span key={i}>{i > 0 ? ' ' : ''}<RichText text={block.text ?? ''} />{i < choice.blocks!.length - 1 ? ' ' : ''}</span>
                      ) : (
                        <SourceCrop key={i} block={block} layout={isSymbol(block) ? 'symbol' : 'inline'}
                          src={'/api/attempts/' + attemptId + '/crops/' + block.sourceId} />
                      ))
                    ) : (
                      <>
                        {!choice.pictureOnly && <RichText text={choice.text} />}
                        {attemptId && choice.blocks?.map((block) => (
                          <SourceCrop key={block.sourceId} block={block} layout={isSymbol(block) ? 'symbol' : 'inline'}
                            src={'/api/attempts/' + attemptId + '/crops/' + block.sourceId} />
                        ))}
                      </>
                    )}
                  </span>
                  {marking && (
                    <span className={`choice-mark ${marking}`}>{markLabel}</span>
                  )}
                  {selected && !multiple && (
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
              {multiple && chosen.length > 1 ? 'Clear selections' : 'Clear selection'}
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
              ? `${correctOptions.length > 1 ? 'CORRECT ANSWERS' : 'CORRECT ANSWER'}: ${correctOptions.map((choice) => choice.label ?? choice.id.toUpperCase()).join(', ')}`
              : solution?.modelAnswer || solution?.explanation ? 'SAMPLE RESPONSE' : 'ANSWER KEY UNAVAILABLE'}
          </div>
          {solution?.modelAnswer && <p><RichText text={solution.modelAnswer} /></p>}
          {solution?.explanation && <p style={{ whiteSpace: 'pre-wrap' }}><RichText text={solution.explanation} /></p>}
        </section>
      )}
    </>
  )
}
