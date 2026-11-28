import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import App from './App'

describe('App', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('renders the Edition heading without console errors', () => {
    const consoleError = vi.spyOn(console, 'error')

    render(<App />)

    expect(screen.getByRole('heading', { name: 'Edition' })).toBeInTheDocument()
    expect(consoleError).not.toHaveBeenCalled()
  })
})
