import { LitElement, css, html, nothing, type TemplateResult } from 'lit'
import { currentPage, navigate } from '../router.js'

/** Admin console shell: dark navigation rail, quiet status bar, content slot. */
export class AppShell extends LitElement {
  static styles = css`
    :host {
      --ink: #0e1b1a;
      --panel: #f7f8f5;
      --signal: #0b7a6e;
      --alert: #b23a2b;
      --line: #c9d2ce;
      --muted: #5a6b66;
      display: block;
      min-height: 100vh;
      background: var(--panel);
      color: var(--ink);
      font-family: system-ui, -apple-system, 'Segoe UI', sans-serif;
      font-size: 14px;
      line-height: 1.5;
    }
    .layout { display: grid; grid-template-columns: 210px 1fr; min-height: 100vh; }
    aside { background: var(--ink); color: #e8efeb; padding: 1.5rem 0; }
    .brand { font-weight: 650; font-size: 1.05rem; padding: 0 1.25rem 1.5rem; letter-spacing: .01em; }
    nav { display: grid; gap: .15rem; }
    nav button {
      appearance: none; border: 0; background: transparent; color: inherit;
      text-align: left; padding: .6rem 1.25rem; cursor: pointer; font: inherit;
      border-left: 3px solid transparent;
    }
    nav button:hover { background: rgba(255,255,255,.06); }
    nav button[aria-current='page'] { border-left-color: var(--signal); color: #fff; }
    nav button:focus-visible, .status button:focus-visible { outline: 2px solid var(--signal); outline-offset: 2px; }
    .foot { margin-top: 2rem; padding: 0 1.25rem; color: #90a39b; font-size: .8rem; }
    main { min-width: 0; }
    .status {
      display: flex; align-items: center; gap: 1.25rem; flex-wrap: wrap;
      padding: .55rem 1.5rem; border-bottom: 1px solid var(--line); background: #fff;
      color: var(--muted); font-size: .82rem;
    }
    .status strong { color: var(--ink); font-weight: 600; }
    .dot { display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: var(--signal); margin-right: .35rem; }
    .content { padding: 1.5rem; }
    @keyframes settle { from { opacity: 0 } to { opacity: 1 } }
    aside, .status { animation: settle 120ms ease-out both; }
    @media (prefers-reduced-motion: reduce) { aside, .status { animation: none } }
    @media (max-width: 760px) {
      .layout { grid-template-columns: 1fr; }
      aside { padding: .75rem 0; }
      .brand { padding-bottom: .75rem; }
      nav { grid-auto-flow: column; grid-auto-columns: 1fr; }
      nav button { text-align: center; border-left: 0; border-bottom: 3px solid transparent; padding: .5rem .25rem; }
      nav button[aria-current='page'] { border-left: 0; border-bottom-color: var(--signal); }
      .foot { display: none; }
    }
  `

  static properties = { page: { state: true } }

  declare page: 'routes' | 'streams' | 'certificates' | 'settings'

  connectedCallback(): void {
    super.connectedCallback()
    this.page = currentPage()
    this._onNavigate = () => { this.page = currentPage() }
    window.addEventListener('popstate', this._onNavigate)
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    window.removeEventListener('popstate', this._onNavigate)
  }

  private _onNavigate = (): void => {}

  private goto(path: string): void {
    navigate(path)
    this.page = currentPage()
  }

  private navButton(label: string, path: string, page: string): TemplateResult {
    return html`<button type="button" aria-current=${this.page === page ? 'page' : nothing}
      @click=${() => this.goto(path)}>${label}</button>`
  }

  render(): TemplateResult {
    return html`
      <div class="layout">
        <aside>
          <div class="brand">gatego / 控制台</div>
          <nav>
            ${this.navButton('站点', '/routes', 'routes')}
            ${this.navButton('透传', '/streams', 'streams')}
            ${this.navButton('证书', '/certificates', 'certificates')}
            ${this.navButton('设置', '/settings', 'settings')}
          </nav>
          <div class="foot">反向代理运维台</div>
        </aside>
        <main>
          <div class="status">
            <span><span class="dot"></span><strong>代理</strong> 监听中</span>
            <span>证书到期告警 0</span>
            <span>未启用登录</span>
          </div>
          <div class="content"><slot></slot></div>
        </main>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'gp-app-shell': AppShell }
}
