import { AppShell } from './components/app-shell.js'
import { CertificatesPage } from './components/certificates-page.js'
import { RoutesPage } from './components/routes-page.js'
import { SettingsPage } from './components/settings-page.js'
import { StreamsPage } from './components/streams-page.js'
import { currentPage, startRouter, subscribe } from './router.js'

if (!customElements.get('gp-routes')) customElements.define('gp-routes', RoutesPage)
if (!customElements.get('gp-certificates')) customElements.define('gp-certificates', CertificatesPage)
if (!customElements.get('gp-settings')) customElements.define('gp-settings', SettingsPage)
if (!customElements.get('gp-streams')) customElements.define('gp-streams', StreamsPage)
if (!customElements.get('gp-app-shell')) customElements.define('gp-app-shell', AppShell)

export function startWhenReady(doc: Document, start: () => void): void {
  if (doc.readyState === 'loading') doc.addEventListener('DOMContentLoaded', start, { once: true })
  else start()
}

export function bootstrap(): void {
  startRouter()
  let shell = document.querySelector('gp-app-shell')
  if (!shell) {
    shell = document.createElement('gp-app-shell')
    document.body.appendChild(shell)
  }
  const content = shell as HTMLElement
  const render = (): void => {
    const page = currentPage()
    content.innerHTML = page === 'routes' ? '<gp-routes></gp-routes>' : `<gp-${page}></gp-${page}>`
  }
  render()
  subscribe(render)
}

if (typeof document !== 'undefined') startWhenReady(document, bootstrap)
