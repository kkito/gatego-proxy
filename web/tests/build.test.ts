// @ts-ignore Node builtins are used only by tests; @types/node is not a project dependency.
import { readFileSync, readdirSync } from 'node:fs'
// @ts-ignore Node builtins are used only by tests; @types/node is not a project dependency.
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

declare const process: { cwd(): string }

const dist = resolve(process.cwd(), 'dist')

describe('production build artifacts', () => {
  it('has index.html referencing hashed assets', () => {
    const html = readFileSync(resolve(dist, 'index.html'), 'utf8')
    expect(html).toContain('<script')
    expect(html).toMatch(/assets\/[A-Za-z0-9_-]+-[A-Za-z0-9_-]{8,}\.js/)
  })

  it('has at least one hashed JS asset in assets/', () => {
    const files = readdirSync(resolve(dist, 'assets')) as string[]
    expect(files.some((name: string) => /^.+-[A-Za-z0-9_-]{8,}\.js$/.test(name))).toBe(true)
  })
})
