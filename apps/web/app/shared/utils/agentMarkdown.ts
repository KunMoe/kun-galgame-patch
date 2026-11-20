import DOMPurify from 'dompurify'
import { Marked } from 'marked'

// GFM also strikes through single tildes, and work titles are full of them:
// 「管乐恋曲！~The bonds of melody~」 rendered struck out in an answer.
const md = new Marked({ async: false, gfm: true, breaks: true }).use({
  tokenizer: {
    del: (src) => (src.startsWith('~~') ? false : undefined)
  }
})

let hooked = false

export const renderAgentMarkdown = (source: string): string => {
  if (!hooked) {
    DOMPurify.addHook('afterSanitizeAttributes', (node) => {
      if (node.tagName === 'A') {
        node.setAttribute('target', '_blank')
        node.setAttribute('rel', 'noopener noreferrer nofollow')
      }
    })
    hooked = true
  }
  const html = md.parse(source) as string
  return DOMPurify.sanitize(html, { FORBID_TAGS: ['img', 'style', 'form'] })
}
