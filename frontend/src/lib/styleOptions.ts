/**
 * 风格指南的可选值与中文标签。设置页负责描边、受光与色数，
 * 视角因为直接决定画面构图，放在生成台；两处共用同一套取值，
 * 避免键名或文案漂移。
 */
export const PERSPECTIVES = [
  ['3/4-topdown-orthographic', '3/4 俯视（正交）'],
  ['top-down', '正俯视'],
  ['side-view', '侧视'],
] as const

export const OUTLINES = [
  ['1px-dark', '1px 深色描边'],
  ['1px-colored', '1px 同色系描边'],
  ['none', '无描边'],
] as const

export const LIGHTS = [
  ['top-left', '左上'],
  ['top-right', '右上'],
  ['top', '顶部'],
] as const