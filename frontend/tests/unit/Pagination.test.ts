import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import Pagination from '../../src/components/Pagination.vue'

describe('Pagination', () => {
  it('renders previous and next controls', () => {
    const wrapper = mount(Pagination, {
      props: { hasNext: true, hasPrev: true, pageSize: 50 }
    })

    expect(wrapper.get('[aria-label="Previous page"]').exists()).toBe(true)
    expect(wrapper.get('[aria-label="Next page"]').exists()).toBe(true)
  })

  it('disables previous on the first page and next on the last page', () => {
    const wrapper = mount(Pagination, {
      props: { hasNext: false, hasPrev: false, pageSize: 50 }
    })

    expect(wrapper.get('[aria-label="Previous page"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[aria-label="Next page"]').attributes('disabled')).toBeDefined()
  })

  it('emits next and prev when the controls are clicked', async () => {
    const wrapper = mount(Pagination, {
      props: { hasNext: true, hasPrev: true, pageSize: 50 }
    })

    await wrapper.get('[aria-label="Next page"]').trigger('click')
    await wrapper.get('[aria-label="Previous page"]').trigger('click')

    expect(wrapper.emitted('next')).toHaveLength(1)
    expect(wrapper.emitted('prev')).toHaveLength(1)
  })

  it('shows the fixed page size and hides the size selector when requested', () => {
    const wrapper = mount(Pagination, {
      props: { hasNext: true, hasPrev: false, pageSize: 50, showPageSize: false }
    })

    expect(wrapper.text()).toContain('50')
    expect(wrapper.find('#page-size').exists()).toBe(false)
  })

  it('shows the size selector by default', () => {
    const wrapper = mount(Pagination, {
      props: { hasNext: true, hasPrev: false, pageSize: 25 }
    })

    expect(wrapper.find('#page-size').exists()).toBe(true)
    expect((wrapper.get('#page-size').element as HTMLSelectElement).value).toBe('25')
  })
})
