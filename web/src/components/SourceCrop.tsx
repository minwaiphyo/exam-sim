import { useState, type CSSProperties } from 'react'
import type { QuestionBlock } from '../exam/types'

// The server renders crops at this many pixels per PDF point.
const pixelsPerPoint = 3

// isSymbol reports whether a crop is small enough to sit inside a line of
// text, as a pasted symbol such as ŷ or w does.
export function isSymbol(block: QuestionBlock) {
  return block.type !== 'text' && !!block.width && !!block.height && block.width <= 48 && block.height <= 32
}

// SourceCrop shows a picture cut from the PDF at its printed size relative
// to the question text, so a small tree stays small and a formula matches
// the words around it. It follows the student's text size setting and never
// grows past the column.
export function SourceCrop({ src, block, layout }: { src: string; block: QuestionBlock; layout?: 'figure' | 'inline' | 'symbol' }) {
  const [loaded, setLoaded] = useState<number>()
  const points = block.width || loaded
  const kind = layout ?? (block.type === 'math' ? 'inline' : 'figure')
  return (
    <img
      className={`source-crop source-crop-${kind}`}
      loading="lazy"
      src={src}
      alt={block.type === 'math' ? 'Formula from the paper' : block.type === 'table' ? 'Table from the paper' : 'Figure from the paper'}
      style={points ? ({ '--crop-points': points } as CSSProperties) : undefined}
      onLoad={(event) => setLoaded(event.currentTarget.naturalWidth / pixelsPerPoint)}
    />
  )
}
