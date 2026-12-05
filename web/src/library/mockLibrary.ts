import { defaultSettings } from '../exam/fixtures'
import type { Paper } from './types'

let connection: Promise<IDBDatabase> | undefined
function database() {
  connection ??= new Promise<IDBDatabase>((resolve, reject) => {
    const email = sessionStorage.getItem('examsim.account')
    if (!email) {
      reject(new Error('Sign in before opening your paper library.'))
      return
    }
    const request = indexedDB.open(
      `examsim-library:${encodeURIComponent(email)}`,
      1,
    )
    request.onupgradeneeded = () =>
      request.result.createObjectStore('papers', { keyPath: 'id' })
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => {
      connection = undefined
      reject(
        new Error(
          'Your paper library could not be opened. Check that browser storage is available.',
        ),
      )
    }
  })
  return connection
}

function initialPapers(): Paper[] {
  const now = Date.now()
  const common = { settings: { ...defaultSettings }, demo: true }
  return [
    {
      ...common,
      id: 'cs101-practice',
      title: 'Introduction to Computer Science',
      course: 'CS101',
      filename: 'CS101_Practice_Assessment.pdf',
      size: 5024,
      uploadedAt: now - 86400000,
      status: 'ready',
      questionCount: 10,
      pageCount: 3,
      sourceUrl: '/mock/cs101-practice-paper.pdf',
    },
    {
      ...common,
      id: 'data-structures',
      title: 'Data Structures',
      course: 'CS201',
      filename: 'CS201_Practice_Paper_02.pdf',
      size: 786432,
      uploadedAt: now - 3600000,
      status: 'needs_review',
      questionCount: 14,
      pageCount: 6,
      settings: {
        ...defaultSettings,
        durationMinutes: 90,
        basicCalculator: false,
      },
    },
    {
      ...common,
      id: 'discrete-maths',
      title: 'Discrete Mathematics',
      course: 'MA102',
      filename: 'MA102_Past_Year_2025.pdf',
      size: 1245184,
      uploadedAt: now - 120000,
      status: 'converting',
      conversionStartedAt: now,
      pageCount: 8,
      settings: { ...defaultSettings, durationMinutes: 90 },
    },
    {
      ...common,
      id: 'calculus',
      title: 'Calculus II',
      course: 'MA201',
      filename: 'MA201_Semester_1_Scanned.pdf',
      size: 3040870,
      uploadedAt: now - 7200000,
      status: 'failed',
      pageCount: 12,
      error:
        'The scanned pages need OCR. Retry to preview the conversion workflow.',
      settings: { ...defaultSettings, durationMinutes: 90 },
    },
  ]
}

// This adapter persists files locally. Production will use the Go import-job API.
export const mockLibrary = {
  async list(): Promise<Paper[]> {
    const db = await database()
    return new Promise((resolve, reject) => {
      const transaction = db.transaction('papers', 'readwrite')
      const store = transaction.objectStore('papers')
      const request = store.getAll()
      let papers: Paper[] = []
      request.onsuccess = () => {
        papers = request.result
        if (!papers.length) {
          papers = initialPapers()
          for (const paper of papers) store.put(paper)
        }
      }
      transaction.oncomplete = () => resolve(papers)
      transaction.onerror = () =>
        reject(new Error('Your papers could not be loaded. Please try again.'))
      transaction.onabort = () =>
        reject(new Error('Loading the paper library was interrupted.'))
    })
  },
  async save(paper: Paper): Promise<void> {
    const db = await database()
    return new Promise((resolve, reject) => {
      const transaction = db.transaction('papers', 'readwrite')
      transaction.objectStore('papers').put(paper)
      transaction.oncomplete = () => resolve()
      transaction.onerror = () =>
        reject(
          new Error(
            'The paper could not be saved on this device. Check available browser storage.',
          ),
        )
      transaction.onabort = () =>
        reject(new Error('Saving the paper was interrupted. Please try again.'))
    })
  },
  async upload(file: File): Promise<Paper> {
    if (!file.name.toLowerCase().endsWith('.pdf'))
      throw new Error('Please choose a PDF file.')
    if (file.size > 20 * 1024 * 1024)
      throw new Error('Choose a PDF smaller than 20 MB for this demo.')
    const signature = new TextDecoder().decode(
      await file.slice(0, 1024).arrayBuffer(),
    )
    if (!signature.includes('%PDF-'))
      throw new Error(
        'This file does not appear to be a valid PDF. Please choose another file.',
      )
    const now = Date.now()
    const paper: Paper = {
      id: crypto.randomUUID(),
      title: file.name.replace(/\.pdf$/i, '').replace(/[_-]+/g, ' '),
      course: 'My upload',
      filename: file.name,
      size: file.size,
      uploadedAt: now,
      status: 'converting',
      conversionStartedAt: now,
      settings: { ...defaultSettings, referenceSheet: false },
      demo: false,
      file,
    }
    await this.save(paper)
    return paper
  },
}
