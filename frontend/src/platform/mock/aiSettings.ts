/**
 * 浏览器 mock 的 AI 设置：持久化设置的结构与默认值。
 */
import type {
  AISettings,
  AISettingsInput,
  AIEditProviderMode,
  OpenAISettingsInput,
} from '../../domain/types'
import type { MockDB } from './model'
import type { MockAIState } from './model'

export function defaultAISettings(): AISettingsInput {
  return {
    defaultProvider: 'comfyui',
    comfy: {
      baseUrl: 'http://127.0.0.1:8188',
    },
    openai: {
      baseUrl: 'https://api.openai.com/v1',
      model: 'gpt-image-1',
      editModel: '',
      editBaseUrl: '',
      textModel: 'gpt-4o-mini',
      size: '1024x1024',
      textProvider: 'shared',
      textBaseUrl: '',
    },
  }
}

export function aiState(db: MockDB): MockAIState {
  if (!db.ai) db.ai = { settings: defaultAISettings(), jobs: [] }
  if (!db.ai.jobs) db.ai.jobs = []
  return db.ai
}

/** 缺少模式的旧配置按独立地址或密钥迁移；显式 shared 不受旧值影响。 */
export function editProviderMode(settings: OpenAISettingsInput): AIEditProviderMode {
  return settings.editProvider ?? (settings.editBaseUrl?.trim() || settings.editApiKey?.trim() ? 'own' : 'shared')
}

export function aiSettingsView(settings: AISettingsInput): AISettings {
  return {
    defaultProvider: settings.defaultProvider,
    comfy: {
      baseUrl: settings.comfy.baseUrl,
    },
    openai: {
      baseUrl: settings.openai.baseUrl,
      model: settings.openai.model,
      editModel: settings.openai.editModel ?? '',
      editProvider: editProviderMode(settings.openai),
      editBaseUrl: settings.openai.editBaseUrl ?? '',
      editHasKey: Boolean(settings.openai.editApiKey),
      textModel: settings.openai.textModel,
      size: settings.openai.size,
      hasKey: Boolean(settings.openai.apiKey),
      textProvider: settings.openai.textProvider === 'own' ? 'own' : 'shared',
      textBaseUrl: settings.openai.textProvider === 'own' ? (settings.openai.textBaseUrl ?? '') : '',
      textHasKey: Boolean(settings.openai.textApiKey),
    },
  }
}

