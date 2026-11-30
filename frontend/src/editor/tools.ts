/**
 * 像素编辑器的工具面板与镜像模式，放在一起，
 * 让页面与取色逻辑共用同一个工具 ID 定义。
 * 标签、图标与按键来自 `lib/editingTools`，与地图编辑器保持一致。
 */
import { EDIT_TOOLS } from '../lib/editingTools'

export const TOOLS = [
  { id: 'pencil', label: EDIT_TOOLS.draw.label, key: EDIT_TOOLS.draw.key, icon: EDIT_TOOLS.draw.icon },
  { id: 'eraser', label: EDIT_TOOLS.erase.label, key: EDIT_TOOLS.erase.key, icon: EDIT_TOOLS.erase.icon },
  { id: 'bucket', label: EDIT_TOOLS.fill.label, key: EDIT_TOOLS.fill.key, icon: EDIT_TOOLS.fill.icon },
  { id: 'eyedropper', label: EDIT_TOOLS.pick.label, key: EDIT_TOOLS.pick.key, icon: EDIT_TOOLS.pick.icon },
  { id: 'line', label: EDIT_TOOLS.line.label, key: EDIT_TOOLS.line.key, icon: EDIT_TOOLS.line.icon },
  { id: 'rect', label: EDIT_TOOLS.rect.label, key: EDIT_TOOLS.rect.key, icon: EDIT_TOOLS.rect.icon },
  { id: 'ellipse', label: EDIT_TOOLS.ellipse.label, key: EDIT_TOOLS.ellipse.key, icon: EDIT_TOOLS.ellipse.icon },
  { id: 'select', label: EDIT_TOOLS.select.label, key: EDIT_TOOLS.select.key, icon: EDIT_TOOLS.select.icon },
  { id: 'lasso', label: EDIT_TOOLS.lasso.label, key: EDIT_TOOLS.lasso.key, icon: EDIT_TOOLS.lasso.icon },
  { id: 'wand', label: EDIT_TOOLS.wand.label, key: EDIT_TOOLS.wand.key, icon: EDIT_TOOLS.wand.icon },
  { id: 'move', label: EDIT_TOOLS.move.label, key: EDIT_TOOLS.move.key, icon: EDIT_TOOLS.move.icon },
] as const

export type ToolId = (typeof TOOLS)[number]['id']

/**
 * 工具槽：同类工具共用一个按钮，右键循环切换。参照专业像素编辑器
 * 的工具栏：默认只显示每个槽的当前工具，需要平铺时再展开。
 */
export const TOOL_SLOTS = [
  { id: 'draw', tools: ['pencil', 'eraser'] },
  { id: 'fill', tools: ['bucket', 'eyedropper'] },
  { id: 'shape', tools: ['line', 'rect', 'ellipse'] },
  { id: 'select', tools: ['select', 'lasso', 'wand'] },
  { id: 'move', tools: ['move'] },
] as const satisfies ReadonlyArray<{ id: string; tools: readonly ToolId[] }>

export type MirrorMode = 'none' | 'x' | 'y' | 'xy'

export const MIRROR_MODES: Array<{ id: MirrorMode; label: string }> = [
  { id: 'none', label: '关' },
  { id: 'x', label: '左右' },
  { id: 'y', label: '上下' },
  { id: 'xy', label: '双轴' },
]
