import { Fragment, type ReactNode } from 'react'

const script = /([_^])\{([^{}]*)\}/g

// RichText shows imported text with its subscripts and superscripts. The
// importer writes a small lowered word as x_{a} and a raised one as x^{2}.
export function RichText({ text }: { text: string }) {
  const parts: ReactNode[] = []
  let last = 0
  for (const match of text.matchAll(script)) {
    const at = match.index ?? 0
    if (at > last) parts.push(text.slice(last, at))
    parts.push(match[1] === '_' ? <sub key={at}>{match[2]}</sub> : <sup key={at}>{match[2]}</sup>)
    last = at + match[0].length
  }
  if (last === 0) return <>{text}</>
  parts.push(text.slice(last))
  return <>{parts.map((part, index) => <Fragment key={index}>{part}</Fragment>)}</>
}
