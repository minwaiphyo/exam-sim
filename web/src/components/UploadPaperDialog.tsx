import { useRef, useState } from 'react'
import { Modal } from './Modal'
import { Icon } from './Icon'
import { importApi } from '../library/importApi'
import { fileSizeLabel, type Paper } from '../library/types'

export function UploadPaperDialog({
  onClose,
  onUploaded,
}: {
  onClose: () => void
  onUploaded: (paper: Paper) => void
}) {
  const [file, setFile] = useState<File | null>(null)
  const [answerKey, setAnswerKey] = useState<File>()
  const [reference, setReference] = useState<File>()
  const [dragging, setDragging] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const select = (file: File | undefined) => {
    setFile(file ?? null)
    setError('')
  }
  return (
    <Modal
      title="Upload a paper"
      onClose={() => {
        if (!busy) onClose()
      }}
    >
      <form
        onSubmit={async (event) => {
          event.preventDefault()
          if (!file) return
          setBusy(true)
          setError('')
          try {
            onUploaded(await importApi.upload(file, answerKey, reference))
            onClose()
          } catch (cause) {
            setError(
              cause instanceof Error
                ? cause.message
                : 'This paper could not be uploaded.',
            )
          } finally {
            setBusy(false)
          }
        }}
      >
        <div className="modal-body upload-dialog-body">
          <p>Add a past-year or practice paper to your library.</p>
          <input
            ref={input}
            id="paper-file"
            type="file"
            accept=".pdf,application/pdf"
            className="visually-hidden"
            onChange={(event) => select(event.target.files?.[0])}
            disabled={busy}
          />
          <label
            htmlFor="paper-file"
            className={`upload-dropzone ${dragging ? 'dragging' : ''}`}
            onDragOver={(event) => {
              event.preventDefault()
              setDragging(true)
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(event) => {
              event.preventDefault()
              setDragging(false)
              if (!busy) select(event.dataTransfer.files[0])
            }}
          >
            <span className="upload-circle">
              <Icon name={file ? 'file' : 'upload'} size={26} />
            </span>
            <strong>{file ? file.name : 'Drop your PDF here'}</strong>
            <span>
              {file ? (
                `${fileSizeLabel(file.size)} · Click to choose another file`
              ) : (
                <>
                  or <span className="upload-browse">browse files</span>
                </>
              )}
            </span>
            <small>PDF files only · Up to 20 MB per file</small>
          </label>
          <div className="upload-attachments">
            <label className="upload-attachment">
              <span>Answer key PDF <small>(optional)</small></span>
              <input
                type="file"
                accept=".pdf,application/pdf"
                disabled={busy}
                onChange={(event) => setAnswerKey(event.target.files?.[0])}
              />
            </label>
            <label className="upload-attachment">
              <span>Reference sheet PDF <small>(optional)</small></span>
              <input
                type="file"
                accept=".pdf,application/pdf"
                disabled={busy}
                onChange={(event) => setReference(event.target.files?.[0])}
              />
            </label>
          </div>
          <p className="upload-review-note">Review the extracted questions before making the exam available for practice.</p>
          {error && (
            <p className="upload-error" role="alert">
              {error}
            </p>
          )}
        </div>
        <footer className="modal-footer">
          <button
            type="button"
            className="button secondary"
            disabled={busy}
            onClick={onClose}
          >
            Cancel
          </button>
          <button
            type="submit"
            className="button primary"
            disabled={!file || busy}
          >
            <Icon name="upload" size={16} />
            {busy ? 'Adding paper…' : 'Upload & convert'}
          </button>
        </footer>
      </form>
    </Modal>
  )
}
