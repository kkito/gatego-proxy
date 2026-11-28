import { LitElement, css, html, type TemplateResult } from 'lit'
import {
  createRoute,
  deleteRoute,
  fetchCertificates,
  fetchRoutes,
  setRouteEnabled,
  updateRoute,
  type Certificate,
  type Route,
  type RouteInput,
} from '../api.js'

/** Admin page for listing and editing proxy routes. */
export class RoutesPage extends LitElement {
  static styles = css`
    :host { display: block; font-family: system-ui, sans-serif; color: #0e1b1a; }
    h1 { font-size: 1.4rem; margin: 0 0 .25rem; }
    p.intro { color: #5a6b66; margin: 0 0 1.25rem; }
    .toolbar { display: flex; justify-content: flex-end; margin-bottom: .75rem; }
    table { border-collapse: collapse; width: 100%; background: #fff; }
    th, td { border: 1px solid #c9d2ce; padding: .45rem .6rem; text-align: left; }
    th { background: #f7f8f5; font-weight: 600; }
    code { font-family: ui-monospace, Menlo, Consolas, monospace; font-size: .9em; }
    .on { color: #0b7a6e; }
    .off { color: #5a6b66; }
    form { margin-top: 1.25rem; background: #fff; border: 1px solid #c9d2ce; padding: 1rem; max-width: 46rem; }
    fieldset { border: 0; border-top: 1px solid #c9d2ce; margin: 0; padding: .9rem 0 0; }
    legend { font-weight: 600; padding: 0 .4rem 0 0; }
    label { display: grid; gap: .2rem; margin-bottom: .55rem; }
    label.inline { display: flex; align-items: center; gap: .4rem; }
    input, select { border: 1px solid #c9d2ce; border-radius: 2px; padding: .35rem .45rem; font: inherit; background: #fff; }
    .row { display: flex; gap: .5rem; align-items: center; flex-wrap: wrap; }
    .error { color: #b23a2b; }
    button { cursor: pointer; border: 1px solid #0b7a6e; background: #0b7a6e; color: white; border-radius: 2px; padding: .35rem .7rem; font: inherit; }
    button.secondary { background: #fff; color: #0b7a6e; }
    button.danger { background: #fff; color: #b23a2b; border-color: #b23a2b; }
    button:focus-visible, input:focus-visible, select:focus-visible { outline: 2px solid #0b7a6e; outline-offset: 1px; }
  `

  static properties = {
    routes: { state: true }, certs: { state: true }, editing: { state: true },
    error: { state: true }, form: { attribute: false },
  }

  declare routes: Route[]
  declare certs: Certificate[]
  declare editing: string | null
  declare error: string
  declare form: RouteInput & { basicAuthPassword?: string }

  constructor() {
    super()
    this.routes = []
    this.certs = []
    this.editing = null
    this.error = ''
    this.form = this.emptyForm()
  }

  connectedCallback(): void {
    super.connectedCallback()
    void this.load()
  }

  private emptyForm(): RouteInput & { basicAuthPassword?: string } {
    return {
      name: '', domain: '', target: '', scheme: 'http', enabled: true, preserveHost: false,
      hostHeader: '', certificateID: '',
      basicAuth: { enabled: false, username: '', realm: '站点', ha1: '' },
      basicAuthPassword: '',
    }
  }

  async load(): Promise<void> {
    try {
      const certs = await fetchCertificates()
      const routes = await fetchRoutes()
      this.routes = routes
      this.certs = Array.isArray(certs) ? certs : []
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private handleAction(event: Event): void {
    const button = (event.target as HTMLElement | null)?.closest<HTMLButtonElement>('button[data-action]')
    if (!button) return
    const action = button.dataset.action
    const id = button.dataset.id
    if (!action || !id) return
    if (action === 'edit') {
      const route = this.routes.find((item) => item.id === id)
      if (route) {
        this.editing = id
        this.form = {
          ...route,
          basicAuth: { enabled: route.basicAuth?.enabled ?? false, username: route.basicAuth?.username ?? '', realm: route.basicAuth?.realm ?? '站点', ha1: route.basicAuth?.ha1 ?? '' },
          basicAuthPassword: '',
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
    const input = event.target as HTMLInputElement | HTMLSelectElement | null
    const name = input?.name
    if (!name) return
    const value = input instanceof HTMLInputElement && input.type === 'checkbox' ? input.checked : input?.value ?? ''
    if (name === 'basicAuthEnabled' || name === 'basicAuthUsername' || name === 'basicAuthPassword') {
      const auth = { ...(this.form.basicAuth ?? { enabled: false, username: '', realm: '站点', ha1: '' }) }
      if (name === 'basicAuthEnabled') auth.enabled = Boolean(value)
      else if (name === 'basicAuthUsername') auth.username = String(value)
      else this.form = { ...this.form, basicAuthPassword: String(value) }
      this.form = { ...this.form, basicAuth: auth }
      return
    }
    this.form = { ...this.form, [name]: value }
  }

  private async handleSubmit(event: Event): Promise<void> {
    event.preventDefault()
    const { basicAuthPassword, ...rest } = this.form
    const input: RouteInput = {
      ...rest,
      basicAuth: { ...(rest.basicAuth ?? { enabled: false, username: '', realm: '站点', ha1: '' }), ...(basicAuthPassword ? { password: basicAuthPassword } : {}) },
    } as RouteInput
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

  private field(label: string, name: string, type = 'text'): TemplateResult {
    return html`<label>${label}<input type=${type} name=${name} .value=${String((this.form as Record<string, unknown>)[name] ?? '')} @input=${this.handleInput} /></label>`
  }

  render(): TemplateResult {
    return html`
      <h1>站点</h1>
      <p class="intro">按域名把请求转发到上游服务。修改后立即生效。</p>
      ${this.error ? html`<p class="error" role="alert">${this.error}</p>` : ''}
      <div class="toolbar"><button @click=${() => { this.editing = null; this.form = this.emptyForm() }}>新增站点</button></div>
      <table @click=${this.handleAction}>
        <thead><tr><th>名称</th><th>域名</th><th>上游</th><th>证书</th><th>状态</th><th>操作</th></tr></thead>
        <tbody>
          ${this.routes.map((route) => html`
            <tr>
              <td>${route.name}</td>
              <td><code>${route.domain}</code></td>
              <td><code>${route.scheme}://${route.target}</code></td>
              <td>${route.certificateID || '—'}</td>
              <td class=${route.enabled ? 'on' : 'off'}>${route.enabled ? '运行中' : '已停用'}</td>
              <td>
                <button class="secondary" data-action="edit" data-id=${route.id}>编辑</button>
                ${route.enabled
                  ? html`<button class="secondary" data-action="disable" data-id=${route.id}>停用</button>`
                  : html`<button class="secondary" data-action="enable" data-id=${route.id}>启用</button>`}
                <button class="danger" data-action="delete" data-id=${route.id}>删除</button>
              </td>
            </tr>`)}
        </tbody>
      </table>
      <form @submit=${this.handleSubmit}>
        <fieldset><legend>基础信息</legend>
          ${this.field('名称', 'name')}${this.field('域名', 'domain')}
        </fieldset>
        <fieldset><legend>转发</legend>
          ${this.field('上游地址', 'target')}${this.field('协议', 'scheme')}${this.field('自定义 Host', 'hostHeader')}
          <label class="inline"><input type="checkbox" name="preserveHost" .checked=${Boolean(this.form.preserveHost)} @change=${this.handleInput} /> 保留请求原始 Host</label>
          <label class="inline"><input type="checkbox" name="enabled" .checked=${Boolean(this.form.enabled)} @change=${this.handleInput} /> 启用该站点</label>
        </fieldset>
        <fieldset><legend>TLS</legend>
          <label>证书<select name="certificateID" .value=${this.form.certificateID ?? ''} @change=${this.handleInput}>
            <option value="">不使用证书</option>
            ${this.certs.map((c) => html`<option value=${c.id}>${(c.domains ?? []).join(', ')}</option>`)}
          </select></label>
        </fieldset>
        <fieldset><legend>访问控制</legend>
          <label class="inline"><input type="checkbox" name="basicAuthEnabled" .checked=${Boolean(this.form.basicAuth?.enabled)} @change=${this.handleInput} /> 启用 Basic Auth</label>
          ${this.field('用户名', 'basicAuthUsername')}${this.field('密码（仅保存哈希）', 'basicAuthPassword', 'password')}
        </fieldset>
        <div class="row"><button type="submit">保存修改</button>
          ${this.editing ? html`<button type="button" class="secondary" @click=${() => { this.editing = null; this.form = this.emptyForm() }}>取消</button>` : ''}
        </div>
      </form>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'gp-routes': RoutesPage }
}
