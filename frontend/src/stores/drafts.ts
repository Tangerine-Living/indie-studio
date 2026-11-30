import { defineStore } from 'pinia'
import { ref } from 'vue'

/**
 * 设定草稿在路由切换与应用重启后依然保留。它们以项目路径为键，
 * 因此两个项目绝不会共享同一个角色的文案或提示词。
 * 已发布的最终内容存放在实体本身（`artPrompt`）或其正文中。
 */
export interface DraftEntry {
  copy: string
  prompt: string
  updatedAt: string
}

type DraftMap = Record<string, Record<string, DraftEntry>>

const STORAGE_KEY = 'pixelbench:lore-drafts'

function read(): DraftMap {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw) as DraftMap
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

export const useDraftsStore = defineStore('loreDrafts', () => {
  const projects = ref<DraftMap>(read())

  function persist() {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(projects.value))
    } catch {
      // 存储已满或被禁用：草稿在本会话内仍可用。
    }
  }

  function get(projectPath: string, entityId: string): DraftEntry | undefined {
    return projects.value[projectPath]?.[entityId]
  }

  function set(projectPath: string, entityId: string, patch: Partial<DraftEntry>) {
    if (!projectPath || !entityId) return
    const byEntity = (projects.value[projectPath] ??= {})
    const entry = (byEntity[entityId] ??= { copy: '', prompt: '', updatedAt: '' })
    Object.assign(entry, patch, { updatedAt: new Date().toISOString() })
    persist()
  }

  function clear(projectPath: string, entityId: string) {
    const byEntity = projects.value[projectPath]
    if (!byEntity) return
    delete byEntity[entityId]
    persist()
  }

  /** 测试辅助：清除所有草稿，且不触及项目文件。 */
  function reset() {
    projects.value = {}
    persist()
  }

  return { projects, get, set, clear, reset }
})
