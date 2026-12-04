import { useState } from 'react'
import { BasicCalculator } from './BasicCalculator'
import { Icon } from './Icon'
import type { ExamSettings } from '../exam/types'

export function formatTime(seconds: number) {
  const safe = Math.max(0, Math.ceil(seconds))
  return `${String(Math.floor(safe / 3600)).padStart(2, '0')}:${String(Math.floor(safe / 60) % 60).padStart(2, '0')}:${String(safe % 60).padStart(2, '0')}`
}
export function ToolKit({
  settings,
  textSize,
  setTextSize,
  onReference,
  onClose,
}: {
  settings: ExamSettings
  textSize: number
  setTextSize: (size: number) => void
  onReference: () => void
  onClose: () => void
}) {
  const [tab, setTab] = useState<'tools' | 'calculator'>('tools')
  const active =
    tab === 'calculator' && settings.basicCalculator ? 'calculator' : 'tools'
  return (
    <aside className="toolkit" aria-label="Tool Kit">
      <div
        className="tool-tabs"
        role="tablist"
        aria-label="Exam tools"
        onKeyDown={(event) => {
          if (
            !settings.basicCalculator ||
            !['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)
          )
            return
          event.preventDefault()
          const next =
            event.key === 'Home'
              ? 'tools'
              : event.key === 'End'
                ? 'calculator'
                : active === 'tools'
                  ? 'calculator'
                  : 'tools'
          setTab(next)
          document.getElementById(`${next}-tab`)?.focus()
        }}
      >
        <button
          id="tools-tab"
          role="tab"
          tabIndex={active === 'tools' ? 0 : -1}
          aria-selected={active === 'tools'}
          aria-controls="tools-panel"
          onClick={() => setTab('tools')}
        >
          Tools
        </button>
        {settings.basicCalculator && (
          <button
            id="calculator-tab"
            role="tab"
            tabIndex={active === 'calculator' ? 0 : -1}
            aria-selected={active === 'calculator'}
            aria-controls="calculator-panel"
            onClick={() => setTab('calculator')}
          >
            Calculator
          </button>
        )}
      </div>
      <div
        className="toolkit-scroll"
        role="tabpanel"
        id={`${active}-panel`}
        aria-labelledby={`${active}-tab`}
      >
        {active === 'calculator' ? (
          <BasicCalculator />
        ) : (
          <>
            <section className="tool-section">
              <h3>Adjust text size</h3>
              <label className="text-size-control">
                <span>Aa</span>
                <input
                  aria-label="Question text size"
                  type="range"
                  min="15"
                  max="23"
                  value={textSize}
                  onChange={(event) => setTextSize(Number(event.target.value))}
                />
                <span>Aa</span>
              </label>
              <button className="text-button" onClick={() => setTextSize(17)}>
                Reset to default
              </button>
            </section>
            <section className="tool-section">
              <h3>Exam documents</h3>
              {settings.referenceSheet ? (
                <button className="document-button" onClick={onReference}>
                  <span className="document-icon">
                    <Icon name="file" size={23} />
                  </span>
                  <span>
                    <strong>Reference sheet</strong>
                    <small>CS101 quick reference · PDF</small>
                  </span>
                  <Icon name="chevronRight" size={17} />
                </button>
              ) : (
                <p className="tool-hint">
                  No reference sheet is available for this exam.
                </p>
              )}
            </section>
          </>
        )}
      </div>
      <button className="close-toolkit" onClick={onClose}>
        Close Tool Kit <Icon name="close" size={15} />
      </button>
    </aside>
  )
}
