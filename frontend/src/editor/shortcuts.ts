/**
 * 编辑器可重绑的单键快捷键。系统级组合键（Ctrl+S / Ctrl+Z / 剪贴板）、
 * 空格平移与 Esc 保持固定：它们跨平台有约定俗成的含义。
 */
import type { ToolId } from './tools'

export type ShortcutGroup = '工具' | '画笔' | '视图' | '播放' | '开关'

export interface ShortcutAction {
  id: string
  label: string
  group: ShortcutGroup
  defaultKey: string
  /** 工具动作对应的工具 ID。 */
  tool?: ToolId
}

export const SHORTCUT_ACTIONS: ShortcutAction[] = [
  { id: 'tool.pencil', label: '画笔', group: '工具', defaultKey: 'b', tool: 'pencil' },
  { id: 'tool.eraser', label: '橡皮', group: '工具', defaultKey: 'e', tool: 'eraser' },
  { id: 'tool.bucket', label: '填充', group: '工具', defaultKey: 'g', tool: 'bucket' },
  { id: 'tool.eyedropper', label: '吸管', group: '工具', defaultKey: 'i', tool: 'eyedropper' },
  { id: 'tool.line', label: '直线', group: '工具', defaultKey: 'l', tool: 'line' },
  { id: 'tool.rect', label: '矩形', group: '工具', defaultKey: 'r', tool: 'rect' },
  { id: 'tool.ellipse', label: '椭圆', group: '工具', defaultKey: 'o', tool: 'ellipse' },
  { id: 'tool.select', label: '矩形选区', group: '工具', defaultKey: 'm', tool: 'select' },
  { id: 'tool.lasso', label: '套索', group: '工具', defaultKey: 'a', tool: 'lasso' },
  { id: 'tool.wand', label: '魔棒', group: '工具', defaultKey: 'w', tool: 'wand' },
  { id: 'tool.move', label: '移动', group: '工具', defaultKey: 'v', tool: 'move' },
  { id: 'brush.smaller', label: '缩小笔刷', group: '画笔', defaultKey: '[' },
  { id: 'brush.larger', label: '放大笔刷', group: '画笔', defaultKey: ']' },
  { id: 'color.swap', label: '交换前景/背景色', group: '画笔', defaultKey: 'x' },
  { id: 'view.zoomIn', label: '放大画布', group: '视图', defaultKey: '=' },
  { id: 'view.zoomOut', label: '缩小画布', group: '视图', defaultKey: '-' },
  { id: 'view.fit', label: '适应窗口', group: '视图', defaultKey: 'f' },
  { id: 'frame.play', label: '播放 / 暂停', group: '播放', defaultKey: 'enter' },
  { id: 'frame.prev', label: '上一帧', group: '播放', defaultKey: 'arrowleft' },
  { id: 'frame.next', label: '下一帧', group: '播放', defaultKey: 'arrowright' },
  { id: 'canvas.pixelPerfect', label: '像素完美手绘', group: '开关', defaultKey: 'p' },
  { id: 'canvas.onion', label: '洋葱皮', group: '开关', defaultKey: 'u' },
]

export type ShortcutMap = Record<string, string>

export const DEFAULT_SHORTCUTS: ShortcutMap = Object.fromEntries(
  SHORTCUT_ACTIONS.map((action) => [action.id, action.defaultKey]),
)

/** 把 KeyboardEvent.key 统一成小写、可存储的形式。 */
export function normalizeShortcutKey(raw: string): string {
  if (raw === ' ') return 'space'
  const key = raw.trim().toLowerCase()
  if (key === ' ') return 'space'
  if (key === 'esc') return 'escape'
  // Shift+= 产生 '+'，和 '=' 是同一个物理键。
  if (key === '+') return '='
  return key
}

/** 合并已保存的映射；未知动作、空键都回退到默认值。 */
export function resolveShortcuts(saved?: Record<string, string> | null): ShortcutMap {
  const out = { ...DEFAULT_SHORTCUTS }
  if (!saved) return out
  for (const action of SHORTCUT_ACTIONS) {
    const key = normalizeShortcutKey(saved[action.id] ?? '')
    if (key) out[action.id] = key
  }
  return out
}

/** 某个按键当前绑定到的动作；没有返回 null。 */
export function actionForKey(map: ShortcutMap, key: string): string | null {
  const normalized = normalizeShortcutKey(key)
  for (const action of SHORTCUT_ACTIONS) {
    if (map[action.id] === normalized) return action.id
  }
  return null
}

/** 同一个按键被多个动作占用时，返回键 → 动作列表。 */
export function shortcutConflicts(map: ShortcutMap): Record<string, string[]> {
  const byKey: Record<string, string[]> = {}
  for (const action of SHORTCUT_ACTIONS) {
    const key = map[action.id]
    if (!key) continue
    byKey[key] = [...(byKey[key] ?? []), action.id]
  }
  return Object.fromEntries(Object.entries(byKey).filter(([, ids]) => ids.length > 1))
}

/** 展示用键名：方向键与回车用符号，其余大写。 */
export function formatShortcutKey(key: string): string {
  switch (key) {
    case 'arrowleft':
      return '←'
    case 'arrowright':
      return '→'
    case 'arrowup':
      return '↑'
    case 'arrowdown':
      return '↓'
    case 'enter':
      return 'Enter'
    case 'space':
      return '空格'
    case 'escape':
      return 'Esc'
    default:
      return key.toUpperCase()
  }
}

export function actionLabel(id: string): string {
  return SHORTCUT_ACTIONS.find((action) => action.id === id)?.label ?? id
}

export function actionTool(id: string): ToolId | null {
  return SHORTCUT_ACTIONS.find((action) => action.id === id)?.tool ?? null
}

export const SHORTCUT_GROUPS: ShortcutGroup[] = ['工具', '画笔', '视图', '播放', '开关']