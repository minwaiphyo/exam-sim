import type { CSSProperties } from 'react'

const paths = {
  check: 'm5 12 4 4L19 6',
  chevronDown: 'm6 9 6 6 6-6',
  chevronRight: 'm9 5 7 7-7 7',
  chevronLeft: 'm15 5-7 7 7 7',
  chevronUp: 'm6 15 6-6 6 6',
  flag: 'M5 21V4m0 0c5-5 9 5 14 0v10c-5 5-9-5-14 0',
  clock: 'M12 8v5l3 2M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0',
  close: 'm6 6 12 12M6 18 18 6',
  filter: 'M4 7h16M7 12h10M10 17h4',
  file: 'M14 2H5v20h14V7l-5-5v5h5M8 12h8M8 16h8',
  calculator: 'M5 2h14v20H5zM8 5h8v4H8zM8 13h1m6 0h1m-8 4h1m6 0h1',
  eyeOff:
    'm3 3 18 18M10.6 10.6a2 2 0 0 0 2.8 2.8M9.5 5.4A11 11 0 0 1 12 5c6 0 10 7 10 7a18 18 0 0 1-4 4.6M6.3 6.3A22 22 0 0 0 2 12s4 7 10 7a11 11 0 0 0 4-.7',
  info: 'M12 11v6m0-10v.1M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0',
  wifi: 'M2 8a16 16 0 0 1 20 0M5 12a11 11 0 0 1 14 0m-10 4a5 5 0 0 1 6 0m-3 4h.01',
  reset: 'M3 10a9 9 0 1 1 1 7M3 3v7h7',
  upload: 'M12 16V3m-5 5 5-5 5 5M4 15v6h16v-6',
  plus: 'M12 5v14M5 12h14',
  search: 'M21 21l-6-6M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0',
  book: 'M12 5C8 2 4 3 2 4v15c4-2 7-1 10 1m0-15c4-3 8-2 10-1v15c-4-2-7-1-10 1V5',
  arrows: 'M3 7h17m-5-5 5 5-5 5M21 17H4m5-5-5 5 5 5',
  shield: 'M12 2 3 6v6c0 5 9 10 9 10s9-5 9-10V6l-9-4m-5 10 3 3 7-7',
  settings: 'M4 7h16M4 17h16M8 4v6m8 4v6',
  alert: 'M12 3 2 21h20L12 3m0 6v5m0 3v.1',
  arrowRight: 'M4 12h16m-6-6 6 6-6 6',
} satisfies Record<string, string>

export function Icon({
  name,
  size = 20,
  style,
}: {
  name: keyof typeof paths
  size?: number
  style?: CSSProperties
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      style={style}
    >
      <path d={paths[name]} />
    </svg>
  )
}
