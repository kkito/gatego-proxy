import { describe, expect, it } from 'vitest'
import { AppShell } from '../src/components/app-shell.js'

describe('gp-app-shell', () => {
  it('renders navigation and status bar in Chinese', async () => {
    if (!customElements.get('gp-app-shell')) customElements.define('gp-app-shell', AppShell)
    const el = document.createElement('gp-app-shell') as AppShell
    document.body.appendChild(el)
    await el.updateComplete
    const text = el.shadowRoot?.textContent ?? ''
    expect(text).toContain('站点')
    expect(text).toContain('证书')
    expect(text).toContain('透传')
    expect(text).toContain('设置')
    expect(text).toContain('代理')
    el.remove()
  })
})
