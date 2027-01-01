// 很小的 Markdown 渲染器。直接生成虚拟节点，不经过 innerHTML，内容里的标签只会原样显示。
import { html, useState } from '../vendor/preact-htm.js'
import { openExternal, copy } from './api.js'
import { Roll } from './motion.js'
import { highlight } from './highlight.js'
import { store } from './store.js'
import { tint } from './shape.js'

const inlineRe = /(`+)([\s\S]+?)\1|\*\*([^*]+?)\*\*|~~([^~]+?)~~|\*([^*\s][^*]*?)\*|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>()，。；！？、"'「」]+)/g

const link = (url, label) => html`<a href=${url} onClick=${e => { e.preventDefault(); openExternal(url) }}>${label}</a>`

// 点名带上那个 bot 自己的颜色。
export const hue = name => { const b = store.state?.bots.find(b => b.name === name); return b ? `--c:${tint(b.color)}` : '' }

// 正在写的时候按词切开，每个词淡入一次。已经出现的词节点不变，不会重播。
const wordRe = /[\u3400-\u9fff\u3000-\u303f\uff00-\uffef]{1,2}|[^\s\u3400-\u9fff\u3000-\u303f\uff00-\uffef]+|\s+/g
const words = (text, fade) => fade && text ? (text.match(wordRe) || []).map(w => html`<span class="w">${w}</span>`) : [text]

export function mentions(text, names, fade) {
  if (!names.length || !/[@＠]/.test(text)) return words(text, fade)
  const out = []
  let last = 0
  for (let i = 0; i < text.length; i++) {
    if (text[i] !== '@' && text[i] !== '＠') continue
    if (i > 0 && /[A-Za-z0-9._-]/.test(text[i - 1])) continue
    const hit = names.find(n => text.startsWith(n, i + 1))
    if (!hit) continue
    out.push(...words(text.slice(last, i), fade), html`<span class="mention" style=${hue(hit)}>@${hit}</span>`)
    i += hit.length
    last = i + 1
  }
  out.push(...words(text.slice(last), fade))
  return out
}

function inline(text, names, fade) {
  const out = []
  let last = 0
  for (const m of text.matchAll(inlineRe)) {
    out.push(...mentions(text.slice(last, m.index), names, fade))
    last = m.index + m[0].length
    if (m[2] !== undefined) out.push(html`<code class=${fade ? 'w' : ''}>${m[2]}</code>`)
    else if (m[3] !== undefined) out.push(html`<strong>${inline(m[3], names, fade)}</strong>`)
    else if (m[4] !== undefined) out.push(html`<del>${inline(m[4], names, fade)}</del>`)
    else if (m[5] !== undefined) out.push(html`<em>${inline(m[5], names, fade)}</em>`)
    else if (m[6] !== undefined) out.push(link(m[7], inline(m[6], names, fade)))
    else out.push(link(m[8], m[8]))
  }
  out.push(...mentions(text.slice(last), names, fade))
  return out
}

function CodeBlock({ code, lang }) {
  const [done, setDone] = useState(false)
  const click = async () => {
    await copy(code)
    setDone(true)
    setTimeout(() => setDone(false), 1500)
  }
  return html`<div class="code">
    <div class="code-head"><span>${lang || 'text'}</span><button onClick=${click}><${Roll} text=${done ? '已复制' : '复制'}/></button></div>
    <pre><code>${highlight(code, lang)}</code></pre>
  </div>`
}

// list 按缩进套成多层。
function list(items, names, fade) {
  const rows = []
  for (let i = 0; i < items.length; i++) {
    const it = items[i]
    const inner = []
    while (i + 1 < items.length && items[i + 1].indent > it.indent) inner.push(items[++i])
    const box = it.text.match(/^\[([ xX])\]\s+(.*)$/)
    rows.push(html`<li class=${(box ? 'todo' : '') + (fade ? ' w' : '')}>${box && html`<span class=${'tick' + (box[1] === ' ' ? '' : ' on')}></span>`}${inline(box ? box[2] : it.text, names, fade)}${inner.length ? list(inner, names, fade) : null}</li>`)
  }
  return items[0].ordered ? html`<ol style=${`--before:${items[0].start - 1}`}>${rows}</ol>` : html`<ul>${rows}</ul>`
}

const itemRe = /^(\s*)([-*+]|\d+[.)、])\s+(.*)$/
const cells = line => line.trim().replace(/^\||\|$/g, '').split('|').map(c => c.trim())

export function Markdown({ text, names = [], fade = false }) {
  const sorted = [...names].sort((a, b) => b.length - a.length)
  const lines = text.replace(/\r\n?/g, '\n').split('\n')
  const out = []
  let para = []
  const flush = () => {
    if (para.length) out.push(html`<p>${para.flatMap((l, i) => i ? [html`<br/>`, ...inline(l, sorted, fade)] : inline(l, sorted, fade))}</p>`)
    para = []
  }
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    const fence = line.match(/^\s*(```+|~~~+)\s*([\w+-]*)/)
    if (fence) {
      flush()
      const body = []
      for (i++; i < lines.length && !lines[i].trim().startsWith(fence[1]); i++) body.push(lines[i])
      out.push(html`<${CodeBlock} code=${body.join('\n')} lang=${fence[2]}/>`)
      continue
    }
    const head = line.match(/^(#{1,4})\s+(.*)$/)
    if (head) {
      flush()
      out.push(html`<div class=${'h h' + head[1].length}>${inline(head[2], sorted, fade)}</div>`)
      continue
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) { flush(); out.push(html`<hr/>`); continue }
    if (itemRe.test(line)) {
      flush()
      const items = []
      for (; i < lines.length; i++) {
        const m = lines[i].match(itemRe)
        if (m) items.push({ indent: m[1].replace(/\t/g, '  ').length, ordered: /\d/.test(m[2]), start: parseInt(m[2]) || 1, text: m[3] })
        else if (items.length && /^\s{2,}\S/.test(lines[i])) items[items.length - 1].text += ' ' + lines[i].trim()
        else if (!lines[i].trim() && itemRe.test(lines[i + 1] || '')) continue
        else break
      }
      i--
      out.push(list(items, sorted, fade))
      continue
    }
    if (line.includes('|') && /^\s*\|?[\s:|-]+\|[\s:|-]*$/.test(lines[i + 1] || '')) {
      flush()
      const header = cells(line)
      const rows = []
      for (i += 2; i < lines.length && lines[i].includes('|'); i++) rows.push(cells(lines[i]))
      i--
      out.push(html`<div class="table"><table><thead><tr>${header.map(c => html`<th>${inline(c, sorted, fade)}</th>`)}</tr></thead>
        <tbody>${rows.map(r => html`<tr>${r.map(c => html`<td>${inline(c, sorted, fade)}</td>`)}</tr>`)}</tbody></table></div>`)
      continue
    }
    if (/^\s*>/.test(line)) {
      flush()
      const body = []
      for (; i < lines.length && /^\s*>/.test(lines[i]); i++) body.push(lines[i].replace(/^\s*>\s?/, ''))
      i--
      out.push(html`<blockquote><${Markdown} text=${body.join('\n')} names=${names} fade=${fade}/></blockquote>`)
      continue
    }
    if (!line.trim()) { flush(); continue }
    para.push(line)
  }
  flush()
  return html`<div class="md">${out}</div>`
}
