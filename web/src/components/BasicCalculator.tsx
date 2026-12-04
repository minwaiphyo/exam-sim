import { useState } from 'react'

function calculate(left: number, right: number, operator: string) {
  if (operator === '+') return left + right
  if (operator === '−') return left - right
  if (operator === '×') return left * right
  return right === 0 ? NaN : left / right
}
export function BasicCalculator() {
  const [display, setDisplay] = useState('0')
  const [left, setLeft] = useState<number | null>(null)
  const [operator, setOperator] = useState('')
  const [replace, setReplace] = useState(false)
  const [expression, setExpression] = useState('')
  const press = (key: string) => {
    if (key === 'AC') {
      setDisplay('0')
      setLeft(null)
      setOperator('')
      setReplace(false)
      setExpression('')
      return
    }
    if (/^[0-9.]$/.test(key)) {
      if (replace || display === 'Error') {
        setDisplay(key === '.' ? '0.' : key)
        setReplace(false)
      } else if (!(key === '.' && display.includes('.')) && display.length < 14)
        setDisplay(display === '0' && key !== '.' ? key : display + key)
      return
    }
    if (display === 'Error') return
    if (key === '⌫') {
      setDisplay(display.length > 1 ? display.slice(0, -1) : '0')
      return
    }
    if (key === '±') {
      setDisplay(String(-Number(display)))
      return
    }
    if (key === '%') {
      setDisplay(String(Number(display) / 100))
      return
    }
    const value = Number(display)
    const result =
      left !== null && operator && !replace
        ? calculate(left, value, operator)
        : value
    if (!Number.isFinite(result)) {
      setDisplay('Error')
      setLeft(null)
      setOperator('')
      setReplace(true)
      return
    }
    const formatted = String(Number(result.toPrecision(12)))
    setDisplay(formatted)
    if (key === '=') {
      setExpression(left !== null ? `${left} ${operator} ${display} =` : '')
      setLeft(null)
      setOperator('')
    } else {
      setLeft(result)
      setOperator(key)
      setExpression(`${formatted} ${key}`)
    }
    setReplace(true)
  }
  const keys = [
    'AC',
    '±',
    '%',
    '÷',
    '7',
    '8',
    '9',
    '×',
    '4',
    '5',
    '6',
    '−',
    '1',
    '2',
    '3',
    '+',
    '⌫',
    '0',
    '.',
    '=',
  ]
  return (
    <div
      className="calculator"
      tabIndex={0}
      aria-label="Basic calculator"
      onKeyDown={(event) => {
        const key =
          (
            {
              '*': '×',
              '/': '÷',
              '-': '−',
              Enter: '=',
              Backspace: '⌫',
              Delete: 'AC',
            } as Record<string, string>
          )[event.key] ?? event.key
        if (keys.includes(key)) {
          event.preventDefault()
          press(key)
        }
      }}
    >
      <div className="calculator-display">
        <span>{expression || 'BASIC CALCULATOR'}</span>
        <output aria-label="Calculator result">{display}</output>
      </div>
      <div className="calculator-keys">
        {keys.map((key) => (
          <button
            key={key}
            className={`${['÷', '×', '−', '+'].includes(key) ? 'operator' : ''} ${key === '=' ? 'equals' : ''}`}
            aria-label={
              key === '⌫'
                ? 'Delete digit'
                : key === 'AC'
                  ? 'Clear calculator'
                  : key
            }
            onClick={() => press(key)}
          >
            {key}
          </button>
        ))}
      </div>
      <p className="tool-hint">You can also use your keyboard.</p>
    </div>
  )
}
