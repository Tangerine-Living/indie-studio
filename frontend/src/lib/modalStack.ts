/**
 * 全局对话框栈。AppModal 用它决定层级与 Escape 归属：
 * 后打开的对话框必须盖住前一个，并且只有最上面那个响应 Esc。
 * 放在模块作用域，保证多个 AppModal 实例共享同一份栈。
 */
import { ref } from 'vue'

export const modalStack = ref<symbol[]>([])

export function pushModal(token: symbol): void {
  if (!modalStack.value.includes(token)) modalStack.value.push(token)
}

export function removeModal(token: symbol): void {
  const index = modalStack.value.indexOf(token)
  if (index >= 0) modalStack.value.splice(index, 1)
}

export function isTopModal(token: symbol): boolean {
  return modalStack.value[modalStack.value.length - 1] === token
}

export function modalStackSize(): number {
  return modalStack.value.length
}
