import { LitElement, css, html, type TemplateResult } from 'lit'
import {
  createStream,
  deleteStream,
  fetchStreams,
  setStreamEnabled,
  updateStream,
  type StreamInput,
  type StreamRule,
} from '../api.js'

const PROTOCOLS = [
  { value: 'trojan', label: 'Trojan' },
  { value: 'hy2', label: 'Hysteria2' },
  { value: 'vless-reality', label: 'VLESS Reality' },
] as const

/** Admin page for TCP/UDP passthrough rules selected by SNI. */
export class StreamsPage extends LitElement {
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
    label { display: grid; gap: .2rem; margin-bottom: .55rem; }
    label.inline { display: flex; align-items: center; gap: .4rem; }
    input, select { border: 1px solid #c9d2ce; border-radius: 2px; padding: .35rem .45rem; font: inherit; background: #fff; }
    .row { display: flex; gap: .5rem; align-items: center; flex-wrap: wrap; }
    .error { color: #b23a2b; }
    button { cursor: pointer; border: 1px solid #0b7a6e; background: #0b7a6e; color: white; border-radius: 2px; padding: .35rem .7rem; font: inherit; }
    button.secondary { background: #fff; color: #0b7a6e; }
    button.danger { background: #fff; color: #b23a2b; border-color: #b23a2b; }
  `

  static properties = { streams: { state: true }, editing: { state: true }, error: { state: true }, form: { attribute: false } }

  declare streams: StreamRule[]
  declare editing: string | null
  declare error: string
  declare form: StreamInput

  constructor() {
    super()
    this.streams = []
    this.editing = null
    this.error = ''
    this.form = this.emptyForm()
  }

  connectedCallback(): void {
    super.connectedCallback()
    void this.load()
  }

  private emptyForm(): StreamInput {
    return { name: '', domain: '', protocol: 'trojan', target: '', enabled: true }
  }

  async load(): Promise<void> {
    try {
      this.streams = await fetchStreams()
      this.error = ''
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err)
    }
  }

  private handleAction(event: Event): void {
    const button = (event.target as HTMLElement | null)?.closest<HTMLButtonElement>('button[data-action]')
    if (!button) return
    const action = button.getAttribute('data-action')
    const id = button.getAttribute('data-id')
    if (!action || !id) return
    if (action === 'edit') {
      const rule = this.streams.find((item) => item.id === id)
      if (rule) {
        this.editing = id
        this.form = { ...rule }
      }
      return
    }
    void this.mutate(async () => {
      if (action === 'delete') await deleteStream(id)
      else if (action === 'enable') await setStreamEnabled(id, true)
      else if (action === 'disable') await setStreamEnabled(id, false)
    })
  }

  private handleInput(event: Event): void {
    const input = event.target as HTMLInputElement | HTMLSelectElement | null
    const name = input?.name
    if (!name) return
    const value = input instanceof HTMLInputElement && input.type === 'checkbox' ? input.checked : input?.value ?? ''
    this.form = { ...this.form, [name]: value }
  }

  private async handleSubmit(event: Event): Promise<void> {
    event.preventDefault()
    await this.mutate(async () => {
      if (this.editing) await updateStream(this.editing, this.form)
      else await createStream(this.form)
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

  private field(label: string, name: string): TemplateResult {
    return html`<label>${label}<input type="text" name=${name} .value=${String((this.form as Record<string, unknown>)[name] ?? '')} @input=${this.handleInput} /></label>`
  }

  private protocolLabel(value: string): string {
    return PROTOCOLS.find((p) => p.value === value)?.label ?? value
  }

  render(): TemplateResult {
    return html`
      <h1>透传</h1>
      <p class="intro">按域名把原始 TCP/UDP 流量转发到 Trojan、Hysteria2 或 VLESS Reality 后端。</p>
      ${this.error ? html`<p class="error" role="alert">${this.error}</p>` : ''}
      <div class="toolbar"><button type="button" @click=${() => { this.editing = null; this.form = this.emptyForm() }}>新增透传</button></div>
      <table>
        <thead><tr><th>名称</th><th>域名</th><th>协议</th><th>后端</th><th>状态</th><th>操作</th></tr></thead>
        <tbody>
          ${this.streams.map((rule) => html`<tr>
            <td>${rule.name}</td><td><code>${rule.domain}</code></td><td>${this.protocolLabel(rule.protocol)}</td>
            <td><code>${rule.target}</code></td>
            <td class=${rule.enabled ? 'on' : 'off'}>${rule.enabled ? '启用' : '禁用'}</td>
            <td>
              <button type="button" data-action="edit" data-id=${rule.id} @click=${this.handleAction}>编辑</button>
              <button type="button" data-action=${rule.enabled ? 'disable' : 'enable'} data-id=${rule.id} @click=${this.handleAction}>${rule.enabled ? '禁用' : '启用'}</button>
              <button type="button" class="danger" data-action="delete" data-id=${rule.id} @click=${this.handleAction}>删除</button>
            </td>
          </tr>`)}
        </tbody>
      </table>
      <form @submit=${this.handleSubmit}>
        ${this.field('名称', 'name')}${this.field('域名', 'domain')}${this.field('后端地址', 'target')}
        <label>协议<select name="protocol" .value=${this.form.protocol ?? 'trojan'} @change=${this.handleInput}>
          ${PROTOCOLS.map((p) => html`<option value=${p.value}>${p.label}</option>`)}
        </select></label>
        <label class="inline"><input type="checkbox" name="enabled" .checked=${Boolean(this.form.enabled)} @change=${this.handleInput} /> 启用</label>
        <div class="row"><button type="submit">保存修改</button>
          ${this.editing ? html`<button type="button" class="secondary" @click=${() => { this.editing = null; this.form = this.emptyForm() }}>取消</button>` : ''}
        </div>
      </form>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'gp-streams': StreamsPage }
}
