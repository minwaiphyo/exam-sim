import { useEffect, useRef, useState } from 'react'
import {
  getDocument,
  GlobalWorkerOptions,
  type PDFDocumentProxy,
  type RenderTask,
} from 'pdfjs-dist'
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { Icon } from './Icon'

GlobalWorkerOptions.workerSrc = workerUrl

export default function PdfReference({ url }: { url: string }) {
  const container = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [pdf, setPdf] = useState<PDFDocumentProxy | null>(null)
  const [pageNumber, setPageNumber] = useState(1)
  const [zoom, setZoom] = useState(1)
  const [width, setWidth] = useState(700)
  const [ready, setReady] = useState(false)
  const [text, setText] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    const task = getDocument({
      url,
      useSystemFonts: true,
    })
    task.promise
      .then((document) => {
        if (active) setPdf(document)
      })
      .catch(() => {
        if (active)
          setError(
            'The reference sheet could not be loaded. Reconnect and reopen it, or use the PDF link below.',
          )
      })
    return () => {
      active = false
      void task.destroy()
    }
  }, [url])

  useEffect(() => {
    const observer = new ResizeObserver((entries) =>
      setWidth(Math.max(180, entries[0].contentRect.width - 40)),
    )
    observer.observe(container.current!)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    if (!pdf) return
    let active = true
    let task: RenderTask | undefined
    setReady(false)
    void (async () => {
      const page = await pdf.getPage(pageNumber)
      if (!active) return
      const original = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({
        scale: (width / original.width) * zoom,
      })
      const outputScale = Math.min(window.devicePixelRatio || 1, 2)
      const target = canvas.current!
      target.width = Math.floor(viewport.width * outputScale)
      target.height = Math.floor(viewport.height * outputScale)
      target.style.width = `${viewport.width}px`
      target.style.height = `${viewport.height}px`
      task = page.render({
        canvas: target,
        viewport,
        transform: [outputScale, 0, 0, outputScale, 0, 0],
      })
      await task.promise
      const content = await page.getTextContent()
      if (active) {
        setText(
          content.items
            .map((item) => ('str' in item ? item.str : ''))
            .join(' '),
        )
        setReady(true)
      }
    })().catch((cause) => {
      if (active && cause?.name !== 'RenderingCancelledException')
        setError(
          'This PDF page could not be displayed. Use the PDF link below.',
        )
    })
    return () => {
      active = false
      task?.cancel()
    }
  }, [pdf, pageNumber, width, zoom])

  return (
    <div className="pdf-reference">
      <div className="pdf-toolbar">
        <span>Read-only reference</span>
        <div>
          <button
            aria-label="Zoom out"
            disabled={zoom <= 0.6}
            onClick={() => setZoom((value) => Math.max(0.6, value - 0.2))}
          >
            −
          </button>
          <output aria-label="PDF zoom">{Math.round(zoom * 100)}%</output>
          <button
            aria-label="Zoom in"
            disabled={zoom >= 2}
            onClick={() => setZoom((value) => Math.min(2, value + 0.2))}
          >
            +
          </button>
          <button className="pdf-fit" onClick={() => setZoom(1)}>
            Fit width
          </button>
        </div>
      </div>
      <div ref={container} className="pdf-scroll">
        {error ? (
          <p role="alert" className="pdf-message">
            {error}
          </p>
        ) : (
          <>
            {!ready && (
              <p role="status" className="pdf-message">
                Loading reference sheet…
              </p>
            )}
            <canvas
              ref={canvas}
              aria-label={`Reference sheet page ${pageNumber}`}
              role="img"
              style={{ visibility: ready ? 'visible' : 'hidden' }}
            />
            {ready && (
              <details className="pdf-text">
                <summary>Text version of this page</summary>
                <p>{text}</p>
              </details>
            )}
          </>
        )}
      </div>
      <div className="pdf-pagination">
        <button
          aria-label="Previous PDF page"
          disabled={pageNumber <= 1}
          onClick={() => setPageNumber((value) => value - 1)}
        >
          <Icon name="chevronLeft" size={15} />
        </button>
        <span>
          Page {pageNumber} of {pdf?.numPages ?? '…'}
        </span>
        <button
          aria-label="Next PDF page"
          disabled={!pdf || pageNumber >= pdf.numPages}
          onClick={() => setPageNumber((value) => value + 1)}
        >
          <Icon name="chevronRight" size={15} />
        </button>
      </div>
    </div>
  )
}
