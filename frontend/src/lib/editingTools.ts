/**
 * 各编辑界面共用的工具定义：标签、图标、单键快捷键只写一次。
 *
 * 像素编辑器与地图编辑器此前各自维护一份工具表，同一个动作因此
 * 有了两套叫法、两个图标和两个按键（填充在像素编辑是 G，在地图是 F；
 * 地图的 G 又被网格占用）。这里按“动作”而不是按页面命名，
 * 页面只挑选自己要用的工具。
 */
import {
  Circle,
  Eraser,
  Lasso,
  Move,
  Mountain,
  PaintBucket,
  Pencil,
  Pipette,
  Shield,
  Slash,
  Square,
  SquareDashed,
  MousePointer2,
  Wand2,
} from 'lucide-vue-next'
import type { Component } from 'vue'

/** 跨页面语义一致的工具动作。 */
export type EditAction =
  | 'draw'
  | 'erase'
  | 'fill'
  | 'pick'
  | 'line'
  | 'rect'
  | 'ellipse'
  | 'select'
  | 'lasso'
  | 'wand'
  | 'move'
  | 'collision'
  | 'object'
  | 'height'

export interface EditToolMeta {
  label: string
  /** 显示用的单键，始终与 `editor/shortcuts.ts` 的默认绑定一致。 */
  key: string
  icon: Component
}

export const EDIT_TOOLS: Record<EditAction, EditToolMeta> = {
  draw: { label: '画笔', key: 'B', icon: Pencil },
  erase: { label: '橡皮', key: 'E', icon: Eraser },
  fill: { label: '填充', key: 'G', icon: PaintBucket },
  pick: { label: '吸管', key: 'I', icon: Pipette },
  line: { label: '直线', key: 'L', icon: Slash },
  rect: { label: '矩形', key: 'R', icon: Square },
  ellipse: { label: '椭圆', key: 'O', icon: Circle },
  select: { label: '矩形选区', key: 'M', icon: SquareDashed },
  lasso: { label: '套索', key: 'A', icon: Lasso },
  wand: { label: '魔棒', key: 'W', icon: Wand2 },
  move: { label: '移动', key: 'V', icon: Move },
  collision: { label: '碰撞', key: 'C', icon: Shield },
  object: { label: '对象', key: 'V', icon: MousePointer2 },
  height: { label: '高度', key: 'H', icon: Mountain },
}

/** 视图类动作也统一：适应窗口在所有画布上都是 F。 */
export const VIEW_KEYS = {
  fit: 'F',
  zoomIn: '+',
  zoomOut: '-',
  grid: 'Shift G',
} as const
