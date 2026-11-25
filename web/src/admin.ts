import { RoutesPage } from './components/routes-page.js'
import { startRouter } from './router.js'

if (!customElements.get('gp-routes')) customElements.define('gp-routes', RoutesPage)

export function startWhenReady(doc: Document, start: () => void): void {
  if (doc.readyState === 'loading') doc.addEventListener('DOMContentLoaded', start, { once: true })
  else start()
}

export function bootstrap(): void {
  startRouter()
  if (!document.querySelector('gp-routes')) {
    document.body.appendChild(document.createElement('gp-routes'))
  }
}

if (typeof document !== 'undefined') startWhenReady(document, bootstrap)
