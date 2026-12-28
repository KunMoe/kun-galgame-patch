import { describe, expect, it } from 'vitest'
import { renderAgentMarkdown } from './agentMarkdown'

describe('renderAgentMarkdown', () => {
  it('keeps the single tildes in work titles', () => {
    const html = renderAgentMarkdown(
      '用《管乐恋曲！~The bonds of melody~》正式出道'
    )
    expect(html).toContain('~The bonds of melody~')
    expect(html).not.toContain('<del>')
  })

  it('still strikes through double tildes', () => {
    expect(renderAgentMarkdown('这是~~删掉~~的')).toContain('<del>删掉</del>')
  })
})
