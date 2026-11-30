import type { GameMap } from '../domain/types'

/** 本地编辑比较用：忽略保存时间、稳定排序对象键。不是安全摘要。 */
export function mapSnapshotKey(map: GameMap): string {
  const { createdAt: _created, updatedAt: _updated, ...content } = map
  return stableJSON(content)
}

export function stableJSON(value: unknown): string {
  return JSON.stringify(value, (_key, item) => {
    if (!item || typeof item !== 'object' || Array.isArray(item)) return item
    return Object.fromEntries(Object.entries(item).sort(([a], [b]) => a.localeCompare(b)))
  })
}
