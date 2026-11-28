import type { JSX } from 'react'

interface IconProps {
  className?: string
}

export function IconPlus({ className = 'h-3.5 w-3.5' }: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.65"
      strokeLinecap="round"
      className={className}
    >
      <path d="M8 3.25v9.5M3.25 8h9.5" />
    </svg>
  )
}

export function IconMinus({ className = 'h-3.5 w-3.5' }: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.65"
      strokeLinecap="round"
      className={className}
    >
      <path d="M3.25 8h9.5" />
    </svg>
  )
}

export function IconCheck({ className = 'h-3.5 w-3.5' }: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      <path d="M3.25 8.5l3 3 6.5-6.75" />
    </svg>
  )
}

export function IconStar({
  filled = false,
  className = 'h-3.5 w-3.5',
}: IconProps & { filled?: boolean }): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill={filled ? 'currentColor' : 'none'}
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinejoin="round"
      className={className}
    >
      <path d="M8 2.25l1.75 3.55 3.92.57-2.84 2.77.67 3.9L8 11.2l-3.5 1.84.67-3.9-2.84-2.77 3.92-.57L8 2.25z" />
    </svg>
  )
}

export function IconExternal({
  className = 'h-3.5 w-3.5',
}: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      <path d="M6.25 3.5H12.5v6.25M12.25 3.75L4.5 11.5" />
    </svg>
  )
}

export function IconSearch({ className = 'h-4 w-4' }: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.65"
      strokeLinecap="round"
      className={className}
    >
      <circle cx="9" cy="9" r="5.5" />
      <path d="M13.25 13.25L16.75 16.75" />
    </svg>
  )
}

export function IconMenu({ className = 'h-5 w-5' }: IconProps): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.65"
      strokeLinecap="round"
      className={className}
    >
      <path d="M3.5 6h13M3.5 10h13M3.5 14h13" />
    </svg>
  )
}

export function IconChevron({
  open = false,
  className = 'h-3.5 w-3.5',
}: IconProps & { open?: boolean }): JSX.Element {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={`${className} transition-transform duration-150 ${
        open ? 'rotate-90' : ''
      }`}
    >
      <path d="M6 4l4 4-4 4" />
    </svg>
  )
}
