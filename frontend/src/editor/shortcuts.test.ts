import { describe, expect, it } from 'vitest'
import {
  DEFAULT_SHORTCUTS,
  actionForKey,
  normalizeShortcutKey,
  resolveShortcuts,
  shortcutConflicts,
} from './shortcuts'

describe('editor shortcuts', () => {
  it('normalizes keys the way the keyboard handler sees them', () => {
    expect(normalizeShortcutKey('B')).toBe('b')
    expect(normalizeShortcutKey('+')).toBe('=')
    expect(normalizeShortcutKey('ArrowLeft')).toBe('arrowleft')
    expect(normalizeShortcutKey(' ')).toBe('space')
  })

  it('merges saved bindings and ignores unknown actions', () => {
    const map = resolveShortcuts({ 'tool.pencil': 'Q', unknown: 'z', 'tool.eraser': '' })
    expect(map['tool.pencil']).toBe('q')
    expect(map['tool.eraser']).toBe(DEFAULT_SHORTCUTS['tool.eraser'])
    expect(map.unknown).toBeUndefined()
  })

  it('finds the action for a key on the current map', () => {
    const map = resolveShortcuts({ 'tool.pencil': 'q' })
    expect(actionForKey(map, 'q')).toBe('tool.pencil')
    expect(actionForKey(map, 'b')).toBeNull()
    expect(actionForKey(map, '#')).toBeNull()
  })

  it('reports duplicate keys', () => {
    const map = resolveShortcuts({ 'tool.pencil': 'x', 'tool.eraser': 'x' })
    const conflicts = shortcutConflicts(map)
    expect(conflicts.x).toEqual(expect.arrayContaining(['tool.pencil', 'tool.eraser']))
  })
})
