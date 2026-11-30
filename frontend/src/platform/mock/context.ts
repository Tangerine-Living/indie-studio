/**
 * mock 平台各方法组共享的状态：数据库句柄、
 * 持久化钩子、设置对象与 AI 队列的管道。
 */
import type { AIJob, CreateOptions, EditorSettings, UpdateSettings } from '../../domain/types'
import { nowISO } from '../../lib/utils'
import type { MockDB, MockOptions } from './model'
import { DEFAULT_STORAGE_KEY, clone, joinPath, loadDB, recordKey, saveDB } from './model'
import { aiState } from './aiSettings'
import { aiJobImages } from './media'
import { makeProjectRecord } from './demo'

export interface MockContext {
  /** 在打开、创建或关闭项目时重新赋值。 */
  db: MockDB
  storageKey: string
  persist: boolean
  commit: () => void
  updateSettings: UpdateSettings
  editorSettings: EditorSettings
  aiListeners: Set<(jobs: AIJob[]) => void>
  emitAIJobs: () => void
  patchAIJob: (id: string, mutate: (job: AIJob) => boolean | void) => void
  scheduleAIJob: (job: AIJob) => void
  promptPath: (title: string, fallback: string) => Promise<string>
}

export function createMockContext(options: MockOptions = {}): MockContext {
  const storageKey = options.storageKey ?? DEFAULT_STORAGE_KEY
  const persist = options.persist ?? true
  const seedDemo = options.seedDemo ?? true

  const ctx: MockContext = {
    db: loadDB(storageKey, persist),
    storageKey,
    persist,
    commit: () => {},
    updateSettings: { channel: 'stable', autoCheck: true },
    editorSettings: { showGrid: true, openMode: 'fit' },
    aiListeners: new Set<(jobs: AIJob[]) => void>(),
    emitAIJobs: () => {},
    patchAIJob: () => {},
    scheduleAIJob: () => {},
    promptPath: async () => '',
  }

  ctx.commit = () => saveDB(storageKey, ctx.db, persist)

  if (Object.keys(ctx.db.projects).length === 0 && seedDemo) {
    const demoOptions: CreateOptions = {
      parentDir: 'C:\\PixelBench\\示例项目',
      name: '小镇广场',
      engine: 'godot',
      tileSize: 32,
      template: 'town-square',
      paletteId: 'default',
    }
    const root = joinPath(demoOptions.parentDir, demoOptions.name)
    const record = makeProjectRecord(root, demoOptions.name, demoOptions)
    ctx.db.projects[recordKey(root)] = record
    ctx.db.recent = [{ path: root, name: demoOptions.name, lastOpenedAt: nowISO() }]
    saveDB(storageKey, ctx.db, persist)
  }

  ctx.emitAIJobs = () => {
    if (ctx.aiListeners.size === 0) return
    const jobs = clone(aiState(ctx.db).jobs)
    for (const listener of ctx.aiListeners) listener(jobs)
  }

  ctx.patchAIJob = (id, mutate) => {
    const state = aiState(ctx.db)
    const job = state.jobs.find((item) => item.id === id)
    if (!job) return
    if (mutate(job) === false) return
    job.updatedAt = nowISO()
    ctx.commit()
    ctx.emitAIJobs()
  }

  /** mock 任务通过短定时器推进，以便演练队列界面。 */
  ctx.scheduleAIJob = (job) => {
    setTimeout(() => {
      ctx.patchAIJob(job.id, (current) => {
        if (current.state !== 'queued') return false
        current.state = 'running'
        current.progress = 25
        current.stage = '模拟生成中'
      })
    }, 40)
    setTimeout(() => {
      ctx.patchAIJob(job.id, (current) => {
        if (current.state !== 'running') return false
        current.progress = 70
        current.stage = '模拟生成中'
      })
    }, 140)
    setTimeout(() => {
      ctx.patchAIJob(job.id, (current) => {
        if (current.state !== 'running') return false
        current.state = 'done'
        current.progress = 100
        current.stage = '完成'
        current.images = aiJobImages(current)
      })
    }, 320)
  }

  ctx.promptPath = async (title, fallback) => {
    try {
      const value = window.prompt(title, fallback)
      return value && value.trim() ? value.trim() : ''
    } catch {
      return ''
    }
  }

  return ctx
}
