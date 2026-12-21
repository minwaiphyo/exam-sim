import { useState, type CSSProperties } from 'react'

// The server renders crops at this many pixels per PDF point.
const pixelsPerPoint = 3

// SourceCrop shows a picture cut from the PDF at its printed size relative
// to the question text, so a small tree stays small and a formula matches
// the words around it. It follows the student's text size setting and never
// grows past the column.
export function SourceCrop({ src, type }: { src: string; type: string }) {
  const [points, setPoints] = useState<number>()
  return (
    <img
      className={`source-crop source-crop-${type === 'math' ? 'inline' : 'figure'}`}
      loading="lazy"
      src={src}
      alt={type === 'math' ? 'Formula from the paper' : type === 'table' ? 'Table from the paper' : 'Figure from the paper'}
      style={points ? ({ '--crop-points': points } as CSSProperties) : undefined}
      onLoad={(event) => setPoints(event.currentTarget.naturalWidth / pixelsPerPoint)}
    />
  )
}
