import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ColorField from './ColorField.vue'

describe('ColorField', () => {
  it('opens an in-app picker instead of the native colour dialog', async () => {
    const wrapper = mount(ColorField, { props: { modelValue: '#3c8fd0' } })
    expect(wrapper.findAll('input[type="color"]')).toHaveLength(0)
    expect(wrapper.text()).toContain('#3c8fd0')

    await wrapper.find('button').trigger('click')
    expect(wrapper.find('input[type="range"]').exists()).toBe(true)
    expect(wrapper.find('input[maxlength="7"]').exists()).toBe(true)
  })

  it('emits a new value from the hex box', async () => {
    const wrapper = mount(ColorField, { props: { modelValue: '#3c8fd0' } })
    await wrapper.find('button').trigger('click')
    const hex = wrapper.find('input[maxlength="7"]')
    ;(hex.element as HTMLInputElement).value = '#ff8800'
    await hex.trigger('change')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['#ff8800'])
  })

  it('puts the eyedropper inside the panel, only when it can sample', async () => {
    const plain = mount(ColorField, { props: { modelValue: '#ffffff' } })
    await plain.find('button').trigger('click')
    expect(plain.find('button[title="从画布上取色"]').exists()).toBe(false)

    const pickable = mount(ColorField, { props: { modelValue: '#ffffff', pickable: true } })
    await pickable.find('button').trigger('click')
    const pick = pickable.find('button[title="从画布上取色"]')
    expect(pick.exists()).toBe(true)
    await pick.trigger('click')
    expect(pickable.emitted('pick')).toHaveLength(1)
  })
})
