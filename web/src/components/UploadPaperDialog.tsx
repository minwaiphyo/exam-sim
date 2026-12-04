import { useRef, useState } from 'react'
import { Modal } from './Modal'
import { Icon } from './Icon'
import { mockLibrary } from '../library/mockLibrary'
import { fileSizeLabel, type Paper } from '../library/types'

export function UploadPaperDialog({
  onClose,
  onUploaded,
}: {
  onClose: () => void
  onUploaded: (paper: Paper) => void
}) {
  const [file, setFile] = useState<File | null>(null)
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
            onUploaded(await mockLibrary.upload(file))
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
            <small>PDF files only · Up to 20 MB for this demo</small>
          </label>
          <div className="upload-explainer">
            <Icon name="info" size={18} />
            <p>
              Conversion is simulated in this prototype. Your original PDF is
              saved in this browser and can be previewed; extracting editable
              questions and OCR will connect to the backend next.
            </p>
          </div>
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
