import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { currentPage, currentPath, navigate, startRouter, stopRouter, subscribe } from '../src/router.js'

describe('router', () => {
  beforeEach(() => {
    history.replaceState({}, '', '/')
  })

  afterEach(() => {
    stopRouter()
    vi.restoreAllMocks()
  })

  it('navigate pushes state, updates currentPath and emits to subscribers', () => {
    const listener = vi.fn()
    const unsubscribe = subscribe(listener)
    navigate('/routes?x=1#top')
    expect(location.pathname).toBe('/routes')
    expect(currentPath()).toBe('/routes?x=1#top')
    expect(listener).toHaveBeenCalledWith('/routes?x=1#top')
    unsubscribe()
    navigate('/other')
    expect(listener).toHaveBeenCalledTimes(1)
  })

  it('navigate supports replaceState', () => {
    history.pushState({}, '', '/first')
    navigate('/second', { replace: true })
    expect(currentPath()).toBe('/second')
    history.back()
  })

  it('startRouter emits on popstate and cleans up listeners', () => {
    const stop = startRouter()
    const listener = vi.fn()
    const unsubscribe = subscribe(listener)
    history.pushState({}, '', '/a')
    history.pushState({}, '', '/b')
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(listener).toHaveBeenCalled()
    stop()
    const count = listener.mock.calls.length
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(listener).toHaveBeenCalledTimes(count)
    unsubscribe()
  })

  it('delegates internal anchor clicks and uses composedPath for shadow DOM', () => {
    const stop = startRouter()
    const listener = vi.fn()
    const unsubscribe = subscribe(listener)

    const link = document.createElement('a')
    link.href = '/admin/routes'
    document.body.appendChild(link)
    const click = new MouseEvent('click', { bubbles: true, composed: true, cancelable: true, button: 0 })
    const pathSpy = vi.spyOn(click, 'composedPath').mockReturnValue([link])
    document.dispatchEvent(click)
    expect(pathSpy).toHaveBeenCalled()
    expect(currentPath()).toBe('/admin/routes')
    expect(click.defaultPrevented).toBe(true)

    const external = document.createElement('a')
    external.href = 'https://example.test/outside'
    document.body.appendChild(external)
    const externalClick = new MouseEvent('click', { bubbles: true, composed: true, cancelable: true, button: 0 })
    vi.spyOn(externalClick, 'composedPath').mockReturnValue([external])
    document.dispatchEvent(externalClick)
    expect(currentPath()).toBe('/admin/routes')

    stop()
    unsubscribe()
  })

  it('keeps subscribers across stop/start cycles and supports repeated starts', () => {
    const listener = vi.fn()
    const unsubscribe = subscribe(listener)

    const firstStop = startRouter()
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(listener).toHaveBeenCalledTimes(1)
    firstStop()

    const secondStop = startRouter()
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(listener).toHaveBeenCalledTimes(2)
    secondStop()

    const thirdStop = startRouter()
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(listener).toHaveBeenCalledTimes(3)
    thirdStop()
    unsubscribe()
  })

  it('currentPage reports streams', () => {
    history.replaceState({}, '', '/streams')
    expect(currentPage()).toBe('streams')
  })
})
