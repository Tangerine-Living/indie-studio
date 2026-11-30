/** Browser-only prompt approval. No model calls, persistence, or credential-bearing views. */
import type { AIJobRequest, GenerationProfile, PreparedLocalPrompt, PromptTranslation, StyleGuide } from '../../domain/types'
import type { MockContext } from './context'
import { AppError } from '../../lib/errors'
import { englishFragment, projectStyleFragment } from '../../lib/promptGlossary'
import { newID } from '../../lib/utils'
import { aiState } from './aiSettings'
import { clone, currentRecord, requireRecord } from './model'

const TTL_MS = 5 * 60 * 1000
const MAX_PREPARED = 32
const HAN = /\p{Script=Han}/u

// Only these exact, known application phrases may use the lossy shared helper.
// Never pass arbitrary user/style text to englishFragment: it drops unknown Han.
const applicationPhrases = [
  '高清像素', '像素密度', '明暗层次', '主体边缘干净', '场景光影', '平滑渐变',
  '照片写实', '3D 渲染', '多余肢体', '柔和阴影', '多余细节', '写实光影',
  '过度锐化', '噪点', '无描边', '深色描边', '同色系描边', '受光来自左上',
  '受光来自右上', '受光来自顶部', '3/4 俯视（正交）', '正俯视', '侧视',
  '像素风', '像素', '抗锯齿', '模糊', '文字', '水印',
]
const dictionary: Array<[string, string]> = [
  ...applicationPhrases.map((phrase): [string, string] => [phrase, englishFragment(phrase)]),
  ['角色', 'character'], ['道具', 'item'], ['木桶', 'barrel'], ['居中', 'centered'],
  ['纯色背景', 'solid color background'], ['无文字', 'no text'],
  ['硬边', 'hard edges'], ['轮廓清晰', 'clean silhouette'],
]
dictionary.sort(([a], [b]) => b.length - a.length)

function strictLocal(text: string): string {
  let out = text
  for (const [zh, en] of dictionary) {
    if (en) out = out.split(zh).join(` ${en} `)
  }
  return out.replace(/[，、；：。]/gu, ', ').replace(/\s+/gu, ' ').trim()
}

/** Deliberately labelled English examples, NOT a complete Chinese translator. */
function simulateTranslation(text: string): string {
  const fixture = text.split('戴着琉璃面具的钟表匠').join('[browser mock translation] a clockmaker wearing a glass mask')
  return strictLocal(fixture).replace(/\p{Script=Han}+/gu,
    '[browser mock translation] a fantasy adventurer wearing a blue cloak')
}

function safeBaseUrl(raw: string): string {
  try {
    const url = new URL(raw)
    return url.protocol === 'https:' || url.protocol === 'http:' ? `${url.origin}${url.pathname}` : ''
  } catch {
    return ''
  }
}

type FinalText = { prompt: string; negative: string }
type PrepareInput = { prompt: string; negativePrompt: string; mode?: 'generate' | 'inpaint' }
type Entry = { value: PreparedLocalPrompt; mode: 'generate' | 'inpaint'; scope: string; expires: number }

/** Match backend ApplyStyle + decorateRequest for prepared text only.
 * No asset-type branching, implicit background/alignment, or style-negative append.
 */
export function preparedProjectText(input: PrepareInput, guide?: StyleGuide, profile?: GenerationProfile): FinalText {
  let prompt = input.prompt.trim()
  const fragment = input.mode === 'inpaint' ? '' : projectStyleFragment(guide)
  if (fragment && !prompt.toLowerCase().includes(fragment.toLowerCase())) {
    prompt = `${prompt.replace(/[ ,]+$/gu, '')}, ${fragment}`
  }
  const trigger = profile?.trigger?.trim()
  if (trigger && !prompt.toLowerCase().includes(trigger.toLowerCase())) prompt = `${trigger}, ${prompt}`
  return { prompt, negative: input.negativePrompt.trim() }
}

export function createPromptPreparation(
  ctx: MockContext,
  finalText: (input: PrepareInput) => FinalText,
) {
  // This closure is created once per platform, not shared with other instances.
  const entries = new Map<string, Entry>()
  const textSettings = () => aiState(ctx.db).settings.openai
  function scope(): string {
    const record = currentRecord(ctx.db)
    const settings = textSettings()
    return JSON.stringify([
      ctx.db.current, record?.session.path, record?.session.project.id,
      record?.session.project.settings.styleGuide, record?.session.project.settings.generation,
      settings.textProvider, settings.textBaseUrl, settings.textModel, settings.textApiKey,
      settings.baseUrl, settings.apiKey,
    ])
  }
  let lastScope = scope()
  function refresh(): string {
    const next = scope()
    if (next !== lastScope) entries.clear()
    lastScope = next
    for (const [id, entry] of entries) {
      if (entry.expires <= Date.now()) entries.delete(id)
    }
    return next
  }
  // Observe existing project/settings commits, including changes later reverted.
  // Keep the original persistence behavior and do not alter other method groups.
  const commit = ctx.commit
  ctx.commit = () => { refresh(); commit() }

  function target() {
    const settings = textSettings()
    const own = settings.textProvider === 'own'
    return {
      baseUrl: safeBaseUrl((own ? settings.textBaseUrl : settings.baseUrl)?.trim() ?? ''),
      model: settings.textModel.trim(),
    }
  }
  function requireTextRoute(): void {
    const settings = textSettings()
    const key = settings.textProvider === 'own' ? settings.textApiKey : settings.apiKey
    if (!target().baseUrl || !target().model || !key?.trim()) {
      throw new AppError('PROVIDER_AUTH', '浏览器模拟翻译需要配置当前文本接口地址、模型与 API Key；独立模式不会回落到共享接口')
    }
  }
  function lookup(id: string): Entry {
    const currentScope = refresh()
    const entry = entries.get(id)
    if (!entry || entry.scope !== currentScope) {
      entries.delete(id)
      throw new AppError('PREPARED_PROMPT_INVALID', '提示词准备已失效、取消或使用，请重新准备')
    }
    return entry
  }
  function translated(prompt: string, negative: string): PromptTranslation {
    const local = { prompt: strictLocal(prompt), negative: strictLocal(negative) }
    if (!HAN.test(local.prompt + local.negative)) return { ...local, source: 'dictionary' }
    requireTextRoute()
    return { prompt: simulateTranslation(prompt), negative: simulateTranslation(negative), source: 'api' }
  }

  return {
    async prepareLocalPrompt(input: PrepareInput): Promise<PreparedLocalPrompt> {
      requireRecord(ctx.db)
      if (!input.prompt.trim()) throw new AppError('INVALID_PROMPT', '请先填写提示词')
      const currentScope = refresh()
      const effective = finalText(input)
      const local = { prompt: strictLocal(effective.prompt), negative: strictLocal(effective.negative) }
      const expires = Date.now() + TTL_MS
      const value: PreparedLocalPrompt = {
        preparedId: newID(), originalPrompt: input.prompt, originalNegative: input.negativePrompt,
        effectivePrompt: effective.prompt, effectiveNegative: effective.negative,
        ...local, needsTranslation: HAN.test(local.prompt + local.negative), source: 'dictionary',
        textTarget: target(), expiresAt: new Date(expires).toISOString(),
      }
      if (entries.size >= MAX_PREPARED) entries.delete(entries.keys().next().value!)
      entries.set(value.preparedId, { value, mode: input.mode === 'inpaint' ? 'inpaint' : 'generate', scope: currentScope, expires })
      return clone(value)
    },
    async translatePreparedPrompt(id: string): Promise<PreparedLocalPrompt> {
      const entry = lookup(id)
      if (entry.value.needsTranslation) {
        const result = translated(entry.value.effectivePrompt, entry.value.effectiveNegative)
        entry.value = { ...entry.value, ...result, source: 'api', needsTranslation: false }
      }
      return clone(entry.value)
    },
    async cancelPreparedPrompt(id: string): Promise<void> {
      entries.delete(id)
    },
    consume(request: AIJobRequest): FinalText {
      const entry = lookup(request.preparedPromptId!)
      const mode = request.mode === 'inpaint' ? 'inpaint' : 'generate'
      if (request.provider !== 'comfyui' || entry.mode !== mode ||
          request.prompt !== entry.value.originalPrompt || request.negativePrompt !== entry.value.originalNegative) {
        throw new AppError('PREPARED_PROMPT_MISMATCH', '提示词原稿或生成模式已改变，请重新准备')
      }
      if (entry.value.needsTranslation) {
        throw new AppError('PROMPT_TRANSLATION_REQUIRED', '仍有未翻译中文，请确认翻译后再提交')
      }
      entries.delete(entry.value.preparedId)
      return { prompt: entry.value.prompt, negative: entry.value.negative }
    },
    async translatePrompt(prompt: string, negative: string): Promise<PromptTranslation> {
      return translated(prompt, negative)
    },
  }
}
