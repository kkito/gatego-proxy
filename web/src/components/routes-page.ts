import { LitElement, css, html, type TemplateResult } from 'lit'
import {
  createRoute,
  deleteRoute,
  fetchRoutes,
  setRouteEnabled,
  updateRoute,
  type Route,
  type RouteInput,
} from '../api.js'

/** Admin page for listing and editing proxy routes. */
export class RoutesPage extends LitElement {
  static styles = css`
    :host { display: block; font-family: system-ui, sans-serif; margin: 1.5rem; color: #1f2937; }
    h1 { font-size: 1.4rem; }
    table { border-collapse: collapse; width: 100%; margin: 1rem 0; }
    th, td { border: 1px solid #d1d5db; padding: 0.4rem 0.6rem; text-align: left; }
    th { background: #f3f4f6; }
    form { display: grid; gap: 0.5rem; max-width: 32rem; }
    label { display: grid; gap: 0.2rem; }
    .row { display: flex; gap: 0.5rem; align-items: center; }
    .error { color: #b91c1c; }
    button { cursor: pointer; }
  `

  static properties = {
    routes: { state: true },
    editing: { state: true },
    error: { state: true },
    form: { attribute: false },
  }

  declare routes: Route[]
  declare editing: string | null
  declare error: string
  declare form: RouteInput

  constructor() {
    super()
    this.routes = []
    this.editing = null
    this.error = ''
    this.form = this.emptyForm()
  }

  connectedCallback(): void {
    super.connectedCallback()
    void this.load()
  }

  private emptyForm(): RouteInput {
    return { name: '', domain: '', target: '', scheme: 'http', enabled: true, preserveHost: false }
  }

  /** Reloads the list from the API so mutations take effect immediately. */
  async load(): Promise<void> {
    try {
      const res = await fetchRoutes()
      this.routes = res.data ?? []
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private handleAction(event: Event): void {
    const target = event.target as HTMLElement | null
    const button = target?.closest<HTMLButtonElement>('button[data-action]')
    if (!button) return
    const action = button.dataset.action
    const id = button.dataset.id
    if (!action || !id) return
    if (action === 'edit') {
      const route = this.routes.find((item) => item.id === id)
      if (route) {
        this.editing = id
        this.form = {
          name: route.name,
          domain: route.domain,
          target: route.target,
          scheme: route.scheme,
          enabled: route.enabled,
          preserveHost: route.preserveHost,
        }
      }
      return
    }
    void this.mutate(async () => {
      if (action === 'delete') await deleteRoute(id)
      else if (action === 'enable') await setRouteEnabled(id, true)
      else if (action === 'disable') await setRouteEnabled(id, false)
    })
  }

  private handleInput(event: Event): void {
    const input = event.target as HTMLInputElement | null
    const name = input?.name
    if (!name) return
    const value = input?.type === 'checkbox' ? !!input.checked : input?.value ?? ''
    this.form = { ...this.form, [name]: value }
  }

  private async handleSubmit(event: Event): Promise<void> {
    event.preventDefault()
    const input: RouteInput = {
      name: this.form.name,
      domain: this.form.domain,
      target: this.form.target,
      scheme: this.form.scheme,
      enabled: this.form.enabled,
      preserveHost: this.form.preserveHost,
    }
    await this.mutate(async () => {
      if (this.editing) await updateRoute(this.editing, input)
      else await createRoute(input)
      this.editing = null
      this.form = this.emptyForm()
    })
  }

  private async mutate(action: () => Promise<unknown>): Promise<void> {
    try {
      await action()
      await this.load()
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  render(): TemplateResult {
    return html`
      <h1>Routes</h1>
      ${this.error ? html`<p class="error" role="alert">${this.error}</p>` : ''}
      <table @click=${this.handleAction}>
        <thead>
          <tr><th>Name</th><th>Domain</th><th>Target</th><th>Enabled</th><th>Actions</th></tr>
        </thead>
        <tbody>
          ${this.routes.map(
            (route) => html`
              <tr>
                <td>${route.name}</td>
                <td>${route.domain}</td>
                <td>${route.scheme}://${route.target}</td>
                <td>${route.enabled ? 'yes' : 'no'}</td>
                <td>
                  <button data-action="edit" data-id=${route.id}>Edit</button>
                  ${route.enabled
                    ? html`<button data-action="disable" data-id=${route.id}>Disable</button>`
                    : html`<button data-action="enable" data-id=${route.id}>Enable</button>`}
                  <button data-action="delete" data-id=${route.id}>Delete</button>
                </td>
              </tr>
            `,
          )}
        </tbody>
      </table>
      <form @submit=${this.handleSubmit}>
        <label>Name <input name="name" .value=${this.form.name} @input=${this.handleInput} /></label>
        <label>Domain <input name="domain" .value=${this.form.domain} @input=${this.handleInput} /></label>
        <label>Target <input name="target" .value=${this.form.target} @input=${this.handleInput} /></label>
        <label>Scheme <input name="scheme" .value=${this.form.scheme} @input=${this.handleInput} /></label>
        <label class="row"><input type="checkbox" name="enabled" .checked=${this.form.enabled} @change=${this.handleInput} /> Enabled</label>
        <label class="row"><input type="checkbox" name="preserveHost" .checked=${this.form.preserveHost} @change=${this.handleInput} /> Preserve host</label>
        <div class="row">
          <button type="submit">${this.editing ? 'Save' : 'Add route'}</button>
          ${this.editing ? html`<button type="button" @click=${() => { this.editing = null; this.form = this.emptyForm() }}>Cancel</button>` : ''}
        </div>
      </form>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'gp-routes': RoutesPage
  }
}
