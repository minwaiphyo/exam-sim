import type { ExamSettings, Question } from './types'

export const exam = {
  id: 'cs101-practice',
  backendId: '00000000-0000-4000-8000-000000000101',
  versionId: 'cs101-practice-v1',
  title: '[Sample Paper] Introduction to Computer Science',
  subtitle: 'CS101 · Practice assessment',
  referenceUrl: '/mock/cs101-reference.pdf',
}
export const defaultSettings: ExamSettings = {
  durationMinutes: 60,
  backwardNavigation: true,
  basicCalculator: true,
  referenceSheet: true,
}
export const questions: Question[] = [
  {
    id: 'q1',
    type: 'multiple_choice',
    topic: 'Algorithms & complexity',
    context:
      'A sorted array contains 1,024 unique integers. A binary search algorithm is used to find a target value in the array.',
    prompt:
      'Which of the following best describes the worst-case time complexity of binary search?',
    choices: [
      { id: 'a', text: 'O(1) — constant time' },
      { id: 'b', text: 'O(log n) — logarithmic time' },
      { id: 'c', text: 'O(n) — linear time' },
      { id: 'd', text: 'O(n²) — quadratic time' },
    ],
  },
  {
    id: 'q2',
    type: 'short_answer',
    topic: 'Algorithms & complexity',
    prompt:
      'Explain why binary search requires its input to be sorted. Answer in two or three sentences.',
  },
  {
    id: 'q3',
    type: 'multiple_choice',
    topic: 'Data structures',
    prompt:
      'Which data structure follows the last-in, first-out (LIFO) principle?',
    choices: [
      { id: 'a', text: 'Queue' },
      { id: 'b', text: 'Stack' },
      { id: 'c', text: 'Linked list' },
      { id: 'd', text: 'Hash table' },
    ],
  },
  {
    id: 'q4',
    type: 'short_answer',
    topic: 'Computer systems',
    prompt:
      'A file is 12 megabytes in size. Assuming 1 megabyte is 1,000,000 bytes, how many bytes does the file contain? Show your calculation.',
  },
  {
    id: 'q5',
    type: 'multiple_choice',
    topic: 'Web architecture',
    context: 'Use the following diagram to answer the question.',
    image: '/mock/request-flow.svg',
    imageAlt:
      'A browser sends an HTTP request to an API, which reads and writes a database.',
    prompt:
      'Which component should validate an exam deadline before accepting a saved answer?',
    choices: [
      { id: 'a', text: 'Only the browser timer' },
      { id: 'b', text: 'The API' },
      { id: 'c', text: 'The CSS stylesheet' },
      { id: 'd', text: 'The PDF viewer' },
    ],
  },
  {
    id: 'q6',
    type: 'multiple_choice',
    topic: 'Databases',
    prompt: 'What is the primary purpose of a database transaction?',
    choices: [
      { id: 'a', text: 'To make every query run in constant time' },
      { id: 'b', text: 'To group operations into one reliable unit of work' },
      { id: 'c', text: 'To replace all application validation' },
      { id: 'd', text: 'To store files in the browser cache' },
    ],
  },
  {
    id: 'q7',
    type: 'short_answer',
    topic: 'Data structures',
    prompt:
      'Describe one practical use of a queue and explain why first-in, first-out ordering is useful in that situation.',
  },
  {
    id: 'q8',
    type: 'multiple_choice',
    topic: 'Computer systems',
    prompt:
      'Which of these is volatile memory, losing its contents when power is removed?',
    choices: [
      { id: 'a', text: 'Solid-state drive (SSD)' },
      { id: 'b', text: 'Read-only memory (ROM)' },
      { id: 'c', text: 'Random-access memory (RAM)' },
      { id: 'd', text: 'Optical disc' },
    ],
  },
  {
    id: 'q9',
    type: 'multiple_choice',
    topic: 'Networking',
    prompt: 'Which protocol is commonly used to securely transfer web content?',
    choices: [
      { id: 'a', text: 'HTTPS' },
      { id: 'b', text: 'FTP' },
      { id: 'c', text: 'SMTP' },
      { id: 'd', text: 'DHCP' },
    ],
  },
  {
    id: 'q10',
    type: 'short_answer',
    topic: 'Web architecture',
    prompt:
      'A student loses their internet connection during an exam. Explain the difference between an answer saved on their device and an answer confirmed by the server.',
  },
]
// Demo review data is separate from question rendering.
export const solutions: Record<
  string,
  { choice?: string; explanation: string }
> = {
  q1: {
    choice: 'b',
    explanation:
      'Binary search halves the remaining search space on each step, giving O(log n) worst-case time.',
  },
  q2: {
    explanation:
      'Sorting lets each comparison determine which half cannot contain the target. Without ordering, that half cannot safely be discarded.',
  },
  q3: {
    choice: 'b',
    explanation: 'A stack removes the most recently added item first.',
  },
  q4: { explanation: '12 × 1,000,000 = 12,000,000 bytes.' },
  q5: {
    choice: 'b',
    explanation:
      'The API must enforce the deadline before committing an answer. A browser timer alone cannot enforce it.',
  },
  q6: {
    choice: 'b',
    explanation:
      'A transaction groups operations so they commit together or are rolled back together.',
  },
  q7: {
    explanation:
      'For example, a print queue processes jobs in arrival order, so earlier jobs are served first.',
  },
  q8: {
    choice: 'c',
    explanation: 'RAM is volatile and requires power to retain its contents.',
  },
  q9: {
    choice: 'a',
    explanation: 'HTTPS uses TLS to protect HTTP traffic in transit.',
  },
  q10: {
    explanation:
      'A device-only answer has not been acknowledged by the server. It must sync before the deadline to count as a committed response.',
  },
}
