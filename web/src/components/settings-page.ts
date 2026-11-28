import { LitElement, css, html, type TemplateResult } from 'lit'
import {
  fetchCertificates, fetchSettings, updateSettings,
  type Certificate, type Settings,
} from '../api.js'

/** Global settings: listeners, ACME, admin TLS/Digest and gzip. */
export class SettingsPage extends LitElement {
  static styles = css`
    :host { display: block; font-family: system-ui, sans-serif; color: #0e1b1a; }
    h1 { font-size: 1.4rem; margin: 0 0 .25rem; }
    p.intro { color: #5a6b66; margin: 0 0 1.25rem; }
    .notice { color: #b23a2b; }
    form { max-width: 44rem; background: #fff; border: 1px solid #c9d2ce; padding: 1rem; }
    fieldset { border: 0; border-top: 1px solid #c9d2ce; margin: 0; padding: .9rem 0 0; }
    legend { font-weight: 600; }
    label { display: grid; gap: .2rem; margin-bottom: .55rem; }
    label.inline { display: flex; align-items: center; gap: .4rem; }
    input, select { border: 1px solid #c9d2ce; border-radius: 2px; padding: .35rem .45rem; font: inherit; }
    button { cursor: pointer; border: 1px solid #0b7a6e; background: #0b7a6e; color: white; border-radius: 2px; padding: .35rem .7rem; font: inherit; }
    .saved { color: #0b7a6e; margin-left: .75rem; }
    .error { color: #b23a2b; }
  `

  static properties = { settings: { state: true }, certs: { state: true }, saved: { state: true }, error: { state: true }, form: { attribute: false } }
  declare settings: Settings | null
  declare certs: Certificate[]
  declare saved: boolean
  declare error: string
  declare form: Record<string, unknown> & { password?: string }

  constructor() {
    super()
    this.settings = null
    this.certs = []
    this.saved = false
    this.error = ''
    this.form = {}
  }

  connectedCallback(): void {
    super.connectedCallback()
    void this.load()
  }

  async load(): Promise<void> {
    try {
      const [settings, certs] = await Promise.all([fetchSettings(), fetchCertificates()])
      this.settings = settings
      this.certs = Array.isArray(certs) ? certs : []
      this.form = {
        listen: settings.listen, tlsListen: settings.tlsListen,
        adminEnabled: settings.admin.enabled, adminListen: settings.admin.listen,
        adminTLSEnabled: settings.admin.tlsEnabled, adminCertID: settings.admin.certificateID,
        authEnabled: settings.auth.enabled, username: settings.auth.username,
        realm: settings.auth.realm, password: '',
        acmeEnabled: settings.acme.enabled, email: settings.acme.email,
        challenge: settings.acme.challenge,
        gzipEnabled: settings.gzip.enabled, minBytes: settings.gzip.minBytes,
      }
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private handleInput(event: Event): void {
    const input = event.target as HTMLInputElement | HTMLSelectElement | null
    if (!input?.name) return
    const value = input instanceof HTMLInputElement && input.type === 'checkbox' ? input.checked : input.value
    this.form = { ...this.form, [input.name]: value }
  }

  private async submit(event: Event): Promise<void> {
    event.preventDefault()
    this.saved = false
    try {
      await updateSettings({
        listen: String(this.form.listen),
        tlsListen: String(this.form.tlsListen),
        admin: {
          enabled: Boolean(this.form.adminEnabled), listen: String(this.form.adminListen),
          tlsEnabled: Boolean(this.form.adminTLSEnabled), certificateID: String(this.form.adminCertID),
        },
        auth: {
          enabled: Boolean(this.form.authEnabled), username: String(this.form.username),
          realm: String(this.form.realm), ha1: '',
          ...(String(this.form.password ?? '') ? { password: String(this.form.password) } : {}),
        },
        acme: {
          enabled: Boolean(this.form.acmeEnabled), email: String(this.form.email),
          directoryURL: '', challenge: String(this.form.challenge), cacheDir: '',
        },
        gzip: { enabled: Boolean(this.form.gzipEnabled), minBytes: Number(this.form.minBytes) },
      } as Parameters<typeof updateSettings>[0])
      this.saved = true
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private field(label: string, name: string, type = 'text'): TemplateResult {
    return html`<label>${label}<input type=${type} name=${name} .value=${String(this.form[name] ?? '')} @input=${this.handleInput} /></label>`
  }

  render(): TemplateResult {
    return html`
      <h1>设置</h1>
      <p class="intro">监听端口、证书自动签发、管理口安全与压缩。</p>
      ${this.error ? html`<p class="error" role="alert">${this.error}</p>` : ''}
      <form @submit=${this.submit}>
        <fieldset><legend>监听</legend>
          ${this.field('HTTP 监听', 'listen')}${this.field('HTTPS 监听（留空关闭）', 'tlsListen')}
          <label class="inline"><input type="checkbox" name="adminEnabled" .checked=${Boolean(this.form.adminEnabled)} @change=${this.handleInput} /> 启用管理口</label>
          ${this.field('管理口监听', 'adminListen')}
        </fieldset>
        <fieldset><legend>ACME</legend>
          <label class="inline"><input type="checkbox" name="acmeEnabled" .checked=${Boolean(this.form.acmeEnabled)} @change=${this.handleInput} /> 启用自动签发</label>
          ${this.field('联系邮箱', 'email')}${this.field('挑战方式（http-01 / tls-alpn-01）', 'challenge')}
        </fieldset>
        <fieldset><legend>管理口安全</legend>
          <label class="inline"><input type="checkbox" name="adminTLSEnabled" .checked=${Boolean(this.form.adminTLSEnabled)} @change=${this.handleInput} /> 管理口启用 HTTPS</label>
          <label>管理口证书<select name="adminCertID" .value=${String(this.form.adminCertID ?? '')} @change=${this.handleInput}>
            <option value="">不启用</option>${this.certs.map((c) => html`<option value=${c.id}>${(c.domains ?? []).join(', ')}</option>`)}
          </select></label>
          <label class="inline"><input type="checkbox" name="authEnabled" .checked=${Boolean(this.form.authEnabled)} @change=${this.handleInput} /> 启用登录（Digest）</label>
          ${this.field('用户名', 'username')}${this.field('Realm', 'realm')}${this.field('新密码（留空不修改）', 'password', 'password')}
          ${this.form.authEnabled && !this.form.adminTLSEnabled ? html`<p class="notice">管理口使用 HTTP 时密码会明文传输，建议启用管理口 HTTPS 或仅在内网访问。</p>` : ''}
        </fieldset>
        <fieldset><legend>压缩</legend>
          <label class="inline"><input type="checkbox" name="gzipEnabled" .checked=${Boolean(this.form.gzipEnabled)} @change=${this.handleInput} /> 启用 gzip</label>
          ${this.field('最小压缩字节数', 'minBytes', 'number')}
        </fieldset>
        <div><button type="submit">保存修改</button>${this.saved ? html`<span class="saved">已保存</span>` : ''}</div>
      </form>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'gp-settings': SettingsPage }
}
