/**
 * 应用自己产出的中文片段（风格锚点、内置负面词）到英文的固定映射。
 * 只处理我们写过的词表，不碰用户手写的提示词——那是「翻译提示词」
 * 按钮的事。词表之外的中文会被丢弃，避免中英混杂送给只认英文的编码器。
 */
import type { StyleGuide } from '../domain/types'

const GLOSSARY: Record<string, string> = {
  高清像素: 'high resolution pixel art',
  像素密度: 'pixel density',
  明暗层次: 'value layering',
  主体边缘干净: 'clean subject edges',
  场景光影: 'scene lighting',
  平滑渐变: 'smooth gradients',
  照片写实: 'photorealistic',
  '3D 渲染': '3d render',
  多余肢体: 'extra limbs',
  柔和阴影: 'soft shadows',
  多余细节: 'excessive detail',
  写实光影: 'realistic lighting',
  过度锐化: 'over-sharpened',
  噪点: 'noise',
  无描边: 'no outline',
  深色描边: 'dark outline',
  同色系描边: 'outline tinted by shading',
  受光来自左上: 'light from the upper left',
  受光来自右上: 'light from the upper right',
  受光来自顶部: 'light from the top',
  '3/4 俯视（正交）': 'three-quarter top-down view',
  正俯视: 'top-down view',
  侧视: 'side view',
  像素风: 'pixel art',
  像素: 'pixel art',
  抗锯齿: 'anti-aliasing',
  模糊: 'blurry',
  文字: 'text',
  水印: 'watermark',
}

const KEYS = Object.keys(GLOSSARY).sort((a, b) => b.length - a.length)

/** 与后端 ApplyStyle 一致：只有明确的风格锚点才启用项目生成约束。保留未知中文。 */
export function projectStyleFragment(guide?: StyleGuide | null): string {
  if (!guide?.stylePrompt.trim()) return ''
  const outline = ({ '1px-dark': '1px dark outline', none: 'no outline', tinted: 'outline tinted by shading' } as Record<string, string>)[guide.outline.trim()] ?? ''
  const light = ({ 'top-left': 'light from the upper left', 'top-right': 'light from the upper right', top: 'light from the top' } as Record<string, string>)[guide.light.trim()] ?? ''
  const perspective = ({ '3/4-topdown-orthographic': 'three-quarter top-down view', 'top-down': 'top-down view', side: 'side view' } as Record<string, string>)[guide.perspective.trim()] ?? ''
  let extra = guide.stylePrompt.trim().toLowerCase()
  for (const [phrase, english] of Object.entries(GLOSSARY)) {
    // 这四项只属于旧负面词表，不在后端 styleGlossary 中。
    if (['抗锯齿', '模糊', '文字', '水印'].includes(phrase)) continue
    if (extra.includes(phrase.toLowerCase()) && !extra.includes(english)) extra += `, ${english}`
  }
  return [outline, light, guide.maxColors > 0 ? `${guide.maxColors} colors or fewer` : '', perspective, extra].filter(Boolean).join(', ')
}

/** 地图功能的显式项目排除项；默认元数据不是用户选择的风格。 */
export function projectStyleNegative(guide?: StyleGuide | null): string {
  return guide?.stylePrompt.trim() ? guide.negativePrompt.trim() : ''
}

/** 把应用已知的中文片段换成英文；剩余汉字与不含字母的碎片丢弃。 */
export function englishFragment(text: string): string {
  let out = text
  for (const key of KEYS) out = out.split(key).join(` ${GLOSSARY[key]} `)
  return out
    .replace(/\d+\s*色以内/g, '')
    // 只按标点切分：英文短语内部的空格要保留（"40 colors or fewer"）。
    .split(/[，,、;；:：。()（）\n\t]+/)
    .map((part) => part.trim())
    .filter((part) => part.length > 0 && /[A-Za-z]/.test(part) && !/[一-鿿]/.test(part))
    .map((part) => part.replace(/\s+/g, ' '))
    .join(', ')
}