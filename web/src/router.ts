export type RouteListener = (path: string) => void

const listeners = new Set<RouteListener>()
let active: { stop: () => void } | undefined

function emit(): void {
  const path = currentPath()
  for (const listener of listeners) listener(path)
}

export function currentPath(): string {
  return location.pathname + location.search + location.hash
}

export function navigate(path: string, options: { replace?: boolean } = {}): void {
  if (path === currentPath()) return
  if (options.replace) history.replaceState({}, '', path)
  else history.pushState({}, '', path)
  emit()
}

export function subscribe(listener: RouteListener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function onClick(event: MouseEvent): void {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  // Lit renders links inside shadow roots; document-level events are
  // retargeted to the host, so inspect the composed path for the real anchor.
  const anchor = event.composedPath().find(
    (node): node is HTMLAnchorElement =>
      (node as Element)?.tagName === 'A' && !!(node as Element).getAttribute?.('href'),
  )
  if (!anchor || anchor.target || anchor.hasAttribute('download') || anchor.rel.split(' ').includes('external')) return
  const url = new URL(anchor.href, location.href)
  if (url.origin !== location.origin || !/^https?:$/.test(url.protocol)) return
  event.preventDefault()
  navigate(url.pathname + url.search + url.hash)
}

/**
 * Installs popstate/click handlers. Each call creates a fresh session so
 * repeated start/stop cycles work and subscribers are never cleared by
 * lifecycle cleanup. The returned function removes only this session's
 * handlers; the newest session's cleanup is also available via stopRouter().
 */
export function startRouter(doc: Document = document, win: Window = window): () => void {
  active?.stop()
  const onPop = (): void => emit()
  win.addEventListener('popstate', onPop)
  doc.addEventListener('click', onClick as EventListener)
  let stopped = false
  const stop = (): void => {
    if (stopped) return
    stopped = true
    win.removeEventListener('popstate', onPop)
    doc.removeEventListener('click', onClick as EventListener)
    if (active?.stop === stop) active = undefined
  }
  active = { stop }
  return stop
}

/** Stops the most recently started router session without touching subscribers. */
export function stopRouter(): void {
  active?.stop()
}

/** Returns the active admin page derived from the URL path. */
export function currentPage(): 'routes' | 'streams' | 'certificates' | 'settings' {
  const path = location.pathname
  if (path.startsWith('/streams')) return 'streams'
  if (path.startsWith('/certificates')) return 'certificates'
  if (path.startsWith('/settings')) return 'settings'
  return 'routes'
}
