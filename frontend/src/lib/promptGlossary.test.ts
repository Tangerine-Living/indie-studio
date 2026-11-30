import { describe, expect, it } from 'vitest'
import type { StyleGuide } from '../domain/types'
import { projectStyleFragment, projectStyleNegative } from './promptGlossary'

const defaults: StyleGuide = { outline: '1px-dark', light: 'top-left', perspective: '3/4-topdown-orthographic', maxColors: 16, stylePrompt: '', negativePrompt: 'blurry, text' }
describe('explicit project style', () => {
  it.each(['', ' \t '])('does not turn default metadata into prompts for empty anchor %j', (stylePrompt) => {
    const guide = { ...defaults, stylePrompt }
    expect(projectStyleFragment(guide)).toBe('')
    expect(projectStyleNegative(guide)).toBe('')
  })
  it('retains complete custom text, including unknown Chinese for strict translation', () => {
    const guide = { ...defaults, stylePrompt: '琉璃面具 with (red:1.2)' }
    expect(projectStyleFragment(guide)).toBe('1px dark outline, light from the upper left, 16 colors or fewer, three-quarter top-down view, 琉璃面具 with (red:1.2)')
    expect(projectStyleNegative(guide)).toBe('blurry, text')
    expect(guide.stylePrompt).toBe('琉璃面具 with (red:1.2)')
  })
  it('disables style without clearing editor metadata', () => {
    const guide = { ...defaults, stylePrompt: 'watercolor' }
    expect(projectStyleFragment(guide)).toContain('watercolor')
    guide.stylePrompt = ''
    expect(projectStyleFragment(guide)).toBe('')
    expect(guide.maxColors).toBe(16)
    expect(guide.outline).toBe('1px-dark')
  })
})
