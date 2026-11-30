import { reactive } from 'vue'

/**
 * 由应用自管的确认与输入对话框。原生 `window.confirm` 会渲染出白色的
 * WebView2 面板，无视应用主题，因此每个破坏性操作都
 * 改为走这条队列。
 */
export interface ConfirmOptions {
  title: string
  message?: string
  /** 用于展示用户即将发送或丢失的值的等宽块。 */
  detail?: string
  confirmText?: string
  cancelText?: string
  tone?: 'default' | 'danger'
}

export interface PromptOptions {
  title: string
  message?: string
  placeholder?: string
  value?: string
  confirmText?: string
}

type Resolver = (value: boolean | string | null) => void

export const dialogState = reactive({
  open: false,
  mode: 'confirm' as 'confirm' | 'prompt',
  title: '',
  message: '',
  detail: '',
  confirmText: '确定',
  cancelText: '取消',
  tone: 'default' as 'default' | 'danger',
  promptValue: '',
  promptPlaceholder: '',
  resolve: null as Resolver | null,
})

function open(): Promise<boolean | string | null> {
  return new Promise((resolve) => {
    dialogState.resolve = resolve
    dialogState.open = true
  })
}

function reset() {
  dialogState.open = false
  dialogState.message = ''
  dialogState.detail = ''
  dialogState.promptValue = ''
  dialogState.promptPlaceholder = ''
}

export async function confirmDialog(options: ConfirmOptions): Promise<boolean> {
  // 不覆盖另一个仍在等待用户的 resolver（否则旧操作会永久悬挂）。
  if (dialogState.open) return false
  dialogState.mode = 'confirm'
  dialogState.title = options.title
  dialogState.message = options.message ?? ''
  dialogState.detail = options.detail ?? ''
  dialogState.confirmText = options.confirmText ?? '确定'
  dialogState.cancelText = options.cancelText ?? '取消'
  dialogState.tone = options.tone ?? 'default'
  const result = await open()
  return result === true
}

export async function promptDialog(options: PromptOptions): Promise<string | null> {
  if (dialogState.open) return null
  dialogState.mode = 'prompt'
  dialogState.title = options.title
  dialogState.message = options.message ?? ''
  dialogState.detail = ''
  dialogState.confirmText = options.confirmText ?? '添加'
  dialogState.cancelText = '取消'
  dialogState.tone = 'default'
  dialogState.promptValue = options.value ?? ''
  dialogState.promptPlaceholder = options.placeholder ?? ''
  const result = await open()
  if (typeof result !== 'string') return null
  return result.trim() || null
}

/** 异步操作只取消自己打开的确认框，不影响其他操作的 resolver。 */
export function createConfirmationController(show: typeof confirmDialog = confirmDialog) {
  let owned: Resolver | null = null
  return {
    async confirm(options: ConfirmOptions): Promise<boolean> {
      if (dialogState.open) return false
      const pending = show(options)
      const resolver = dialogState.resolve
      owned = resolver
      try { return await pending }
      finally { if (owned === resolver) owned = null }
    },
    cancel() {
      if (owned && dialogState.resolve === owned) settleDialog(false)
      owned = null
    },
  }
}

/** 由对话框宿主调用；恰好解析一次待定的 Promise。 */
export function settleDialog(confirmed: boolean) {
  const resolve = dialogState.resolve
  if (!resolve) return
  const value =
    dialogState.mode === 'prompt' ? (confirmed ? dialogState.promptValue : null) : confirmed
  reset()
  dialogState.resolve = null
  resolve(value)
}
