import type { Question } from './types'

// A multiple-select answer stores the chosen option ids in option order,
// joined by a comma, the same way the server reads it. Option ids never
// contain a comma.
const separator = ','

export function isMultipleSelect(question: Pick<Question, 'type' | 'selection'>) {
  return question.type === 'multiple_choice' && question.selection === 'multiple'
}

export function selectedIds(value: string | undefined) {
  return (value ?? '').split(separator).map((id) => id.trim()).filter(Boolean)
}

// toggleChoice adds or removes one option, keeping the options in the order
// the question lists them.
export function toggleChoice(question: Question, value: string, id: string) {
  const chosen = new Set(selectedIds(value))
  if (chosen.has(id)) chosen.delete(id)
  else chosen.add(id)
  return (question.choices ?? []).map((choice) => choice.id).filter((choiceId) => chosen.has(choiceId)).join(separator)
}

// isCorrectAnswer marks a multiple-select answer right only when it picks
// exactly the correct options.
export function isCorrectAnswer(question: Question, correctIds: string[], value: string | undefined) {
  if (!isMultipleSelect(question)) return correctIds.includes(value ?? '')
  const chosen = selectedIds(value)
  return chosen.length === correctIds.length && chosen.every((id) => correctIds.includes(id))
}
