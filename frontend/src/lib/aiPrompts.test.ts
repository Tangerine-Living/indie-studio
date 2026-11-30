import { describe, expect, it } from 'vitest'
import { cleanCopyText, cleanImagePrompt } from './aiPrompts'

describe('cleanCopyText', () => {
  it('strips fences, labels, bullets and blank lines', () => {
    const raw = '```\n文案：\n- 骑士推开木门。\n- 风雪灌进来。\n```'
    expect(cleanCopyText(raw)).toBe('骑士推开木门。\n风雪灌进来。')
  })

  it('drops "以下是" style preambles and wrapping quotes', () => {
    expect(cleanCopyText('以下是这段文案：\n“广场上只剩一盏路灯。”')).toBe('广场上只剩一盏路灯。')
  })

  it('returns an empty string when nothing usable remains', () => {
    expect(cleanCopyText('  \n```\n```')).toBe('')
  })
})

describe('cleanImagePrompt', () => {
  it('flattens a numbered list into one comma-separated prompt', () => {
    const raw = '提示词：\n1. 像素风骑士，\n2. 全身，纯色背景\n'
    expect(cleanImagePrompt(raw)).toBe('像素风骑士，全身，纯色背景')
  })

  it('removes wrapping quotes and duplicate separators', () => {
    expect(cleanImagePrompt('“像素风，木箱，，”')).toBe('像素风，木箱')
  })

  it('keeps one line when the model answers in paragraphs', () => {
    expect(cleanImagePrompt('像素风道具。\n主体居中。\n纯色背景。')).toBe('像素风道具，主体居中，纯色背景')
  })
})