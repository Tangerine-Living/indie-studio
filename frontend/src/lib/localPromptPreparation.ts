import type { LocalPromptInput, PreparedLocalPrompt } from '../domain/types'
import { parsePreparedLocalPrompt } from '../domain/schema'
import { platform } from '../platform'
import { confirmDialog, dialogState, settleDialog, type ConfirmOptions } from './dialogs'

// 同一时间只允许一个准备流程占用确认框，防止重复翻译计费。
let active: symbol | null = null

export function createLocalPromptPreparation() {
  const owner = Symbol('local-prompt')
  let revision = 0
  let running = false
  let preparedId = ''
  let cached: { key: string; value: PreparedLocalPrompt } | null = null
  let ownedResolver: typeof dialogState.resolve = null

  function discard(id: string) {
    if (id) void platform.cancelPreparedPrompt(id).catch(() => {})
  }

  function cancel() {
    revision++
    cached = null
    const id = preparedId
    preparedId = ''
    discard(id)
    if (ownedResolver && dialogState.resolve === ownedResolver) settleDialog(false)
    ownedResolver = null
  }

  async function confirm(options: ConfirmOptions): Promise<boolean> {
    if (dialogState.open) return false
    const pending = confirmDialog(options)
    const resolver = dialogState.resolve
    ownedResolver = resolver
    try { return await pending }
    finally { if (ownedResolver === resolver) ownedResolver = null }
  }

  async function prepare(input: LocalPromptInput, isCurrent: () => boolean): Promise<PreparedLocalPrompt | null> {
    if (running || active !== null || !isCurrent()) return null
    const snapshot = { ...input, prompt: input.prompt.trim(), negativePrompt: input.negativePrompt.trim() }
    const key = JSON.stringify(snapshot)
    if (cached && cached.key === key && Date.parse(cached.value.expiresAt) > Date.now()) return cached.value
    cancel()
    const token = revision
    running = true
    active = owner
    const current = () => token === revision && isCurrent()
    let retained = false
    try {
      let result = parsePreparedLocalPrompt(await platform.prepareLocalPrompt(snapshot))
      preparedId = result.preparedId
      if (!current()) return null
      if (result.needsTranslation) {
        const target = result.textTarget
        if (!await confirm({
          title: '发送文字到文本模型',
          message: '只发送下列正向和负面文字用于翻译，可能产生费用。不发送参考图、原图、蒙版、素材文件或本地路径。已发送的请求即使取消也可能计费。',
          detail: [
            platform.kind === 'mock' ? '浏览器模拟：不会真正请求文本接口，译文仅用于演练。' : '',
            `接口：${target.baseUrl || '未配置，请先到设置填写文本接口'}`,
            `模型：${target.model || '未配置'}`,
            `正向原文（含项目风格和触发词）：\n${result.effectivePrompt}`,
            `负面原文：\n${result.effectiveNegative || '（空）'}`,
          ].filter(Boolean).join('\n\n'),
          confirmText: '发送并翻译',
        }) || !current()) return null
        result = parsePreparedLocalPrompt(await platform.translatePreparedPrompt(result.preparedId))
        if (!current()) return null
        if (result.preparedId !== preparedId || result.needsTranslation) throw new Error('翻译结果尚未完整准备，已停止生成')
      }
      if (result.originalPrompt !== snapshot.prompt || result.originalNegative !== snapshot.negativePrompt) {
        throw new Error('提示词准备结果与当前原稿不一致，请重新准备')
      }
      if (result.effectivePrompt !== result.prompt || result.effectiveNegative !== result.negative) {
        if (!await confirm({
          title: '核对英文提示词',
          message: '核对主体、数量、姿态和排除要求。确认只准备下列英文，原中文草稿保持不变；之后仍需确认生成。',
          detail: [
            platform.kind === 'mock' && result.source === 'api' ? '浏览器模拟译文：仅用于演练，不代表真实翻译质量。' : '',
            `正向原文（含项目风格和触发词）：\n${result.effectivePrompt}`,
            `执行英文：\n${result.prompt}`,
            `负面原文：\n${result.effectiveNegative || '（空）'}`,
            `执行负面英文：\n${result.negative || '（空）'}`,
          ].filter(Boolean).join('\n\n'),
          confirmText: '确认译文',
        }) || !current()) return null
      }
      if (!current() || Date.parse(result.expiresAt) <= Date.now()) return null
      cached = { key, value: result }
      retained = true
      return result
    } catch (error) {
      if (!current()) return null
      throw error
    } finally {
      if (!retained) {
        discard(preparedId)
        preparedId = ''
      }
      running = false
      if (active === owner) active = null
    }
  }

  return { prepare, cancel, release: cancel }
}
