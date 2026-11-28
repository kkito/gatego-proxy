import { LitElement, css, html, type TemplateResult } from 'lit'
import {
  createCertificate, deleteCertificate, fetchCertificates, renewCertificate,
  type Certificate,
} from '../api.js'

/** Certificate management: issuance, renewal, status and removal. */
export class CertificatesPage extends LitElement {
  static styles = css`
    :host { display: block; font-family: system-ui, sans-serif; color: #0e1b1a; }
    h1 { font-size: 1.4rem; margin: 0 0 .25rem; }
    p.intro { color: #5a6b66; margin: 0 0 1.25rem; }
    table { border-collapse: collapse; width: 100%; background: #fff; }
    th, td { border: 1px solid #c9d2ce; padding: .45rem .6rem; text-align: left; }
    th { background: #f7f8f5; font-weight: 600; }
    code { font-family: ui-monospace, Menlo, Consolas, monospace; }
    .warn { color: #b23a2b; font-weight: 600; }
    .error { color: #b23a2b; }
    form { margin-top: 1.25rem; background: #fff; border: 1px solid #c9d2ce; padding: 1rem; max-width: 40rem; display: grid; gap: .5rem; }
    label { display: grid; gap: .2rem; }
    input, select { border: 1px solid #c9d2ce; border-radius: 2px; padding: .35rem .45rem; font: inherit; }
    button { cursor: pointer; border: 1px solid #0b7a6e; background: #0b7a6e; color: white; border-radius: 2px; padding: .35rem .7rem; font: inherit; }
    button.secondary { background: #fff; color: #0b7a6e; }
    button.danger { background: #fff; color: #b23a2b; border-color: #b23a2b; }
  `

  static properties = { certs: { state: true }, error: { state: true }, form: { attribute: false } }
  declare certs: Certificate[]
  declare error: string
  declare form: { name: string; domains: string; provider: string; email: string }

  constructor() {
    super()
    this.certs = []
    this.error = ''
    this.form = { name: '', domains: '', provider: 'letsencrypt', email: '' }
  }

  connectedCallback(): void {
    super.connectedCallback()
    void this.load()
  }

  async load(): Promise<void> {
    try {
      this.certs = await fetchCertificates()
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private daysLeft(c: Certificate): number {
    if (!c.notAfter) return 0
    return Math.max(0, Math.ceil((c.notAfter * 1000 - Date.now()) / 86400000))
  }

  private async action(event: Event): Promise<void> {
    const button = (event.target as HTMLElement | null)?.closest<HTMLButtonElement>('button[data-action]')
    if (!button) return
    const id = button.dataset.id
    if (!id) return
    try {
      if (button.dataset.action === 'renew') await renewCertificate(id)
      else await deleteCertificate(id)
      await this.load()
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private handleInput(event: Event): void {
    const input = event.target as HTMLInputElement | HTMLSelectElement | null
    if (!input?.name) return
    this.form = { ...this.form, [input.name]: input.value }
  }

  private async submit(event: Event): Promise<void> {
    event.preventDefault()
    try {
      await createCertificate({
        name: this.form.name,
        domains: this.form.domains.split(/[\s,]+/).filter(Boolean),
        provider: this.form.provider,
        email: this.form.email || undefined,
      })
      this.form = { name: '', domains: '', provider: 'letsencrypt', email: '' }
      await this.load()
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  render(): TemplateResult {
    return html`
      <h1>证书</h1>
      <p class="intro">签发、续签和移除 HTTPS 证书。到期前 30 天会自动续签。</p>
      ${this.error ? html`<p class="error" role="alert">${this.error}</p>` : ''}
      <table @click=${this.action}>
        <thead><tr><th>名称</th><th>域名</th><th>状态</th><th>剩余</th><th>操作</th></tr></thead>
        <tbody>
          ${this.certs.map((c) => {
            const days = this.daysLeft(c)
            return html`<tr>
              <td>${c.name}</td><td><code>${(c.domains ?? []).join(', ')}</code></td>
              <td>${c.status}${c.lastError ? html` — ${c.lastError}` : ''}</td>
              <td class=${days < 30 ? 'warn' : ''}>${days} 天</td>
              <td>
                <button class="secondary" data-action="renew" data-id=${c.id}>立即续签</button>
                <button class="danger" data-action="delete" data-id=${c.id}>删除</button>
              </td>
            </tr>`
          })}
        </tbody>
      </table>
      <form @submit=${this.submit}>
        <label>名称<input name="name" .value=${this.form.name} @input=${this.handleInput} /></label>
        <label>域名（用逗号分隔）<input name="domains" .value=${this.form.domains} @input=${this.handleInput} /></label>
        <label>来源<select name="provider" .value=${this.form.provider} @change=${this.handleInput}>
          <option value="letsencrypt">Let's Encrypt</option><option value="custom">自定义证书</option>
        </select></label>
        <label>联系邮箱<input name="email" .value=${this.form.email} @input=${this.handleInput} /></label>
        <button type="submit">签发证书</button>
      </form>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'gp-certificates': CertificatesPage }
}
