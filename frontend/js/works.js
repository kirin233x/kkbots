// 成果：在应用里直接看 bot 做出来的网页、图片、文档、表格。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, set, act, name, jump, toast } from './store.js'
import { Icon, Modal, Segments, time } from './ui.js'
import { Markdown } from './markdown.js'
import { highlight } from './highlight.js'
import { Items } from './motion.js'
import { size } from './files.js'
import { native } from './phone.js'

export const peek = id => set({ modal: { type: 'work', id, back: store.modal?.type === 'works' ? store.modal : null } })

const kinds = { page: '网页', image: '图片', pdf: 'PDF', doc: '文档', table: '表格', text: '文字', other: '文件' }
const icons = { page: 'globe', image: 'image', table: 'table' }
export const workIcon = kind => icons[kind] || 'file'

// rows 拆 CSV。引号里的逗号和换行不算分隔。
export function rows(text, sep = ',', max = 1000) {
  const out = []
  let row = [], cell = '', quoted = false
  const end = () => { row.push(cell); cell = '' }
  for (let i = 0; i < text.length && out.length < max; i++) {
    const c = text[i]
    if (quoted) {
      if (c !== '"') cell += c
      else if (text[i + 1] === '"') { cell += '"'; i++ }
      else quoted = false
    } else if (c === '"' && !cell) quoted = true
    else if (c === sep) end()
    else if (c === '\n') { end(); out.push(row); row = [] }
    else if (c !== '\r') cell += c
  }
  if ((cell || row.length) && out.length < max) { end(); out.push(row) }
  return out
}

function Table({ s }) {
  const all = rows(s.text, /\.tsv$/i.test(s.name) ? '\t' : ',')
  const wide = Math.max(1, ...all.slice(0, 50).map(r => r.length))
  const cells = r => Array.from({ length: wide }, (_, i) => r[i] ?? '')
  return html`<div class="sheet-view"><table><thead><tr>${cells(all[0] || []).map(c => html`<th>${c}</th>`)}</tr></thead>
    <tbody>${all.slice(1).map((r, i) => html`<tr key=${i}>${cells(r).map(c => html`<td class=${/^-?[\d,.]+%?$/.test(c) ? 'num' : ''}>${c}</td>`)}</tr>`)}</tbody></table>
    ${(all.length >= 1000 || s.cut) && html`<p class="faint">太长了，只显示前面 ${all.length} 行。</p>`}</div>`
}

function Inside({ s }) {
  switch (s.kind) {
    case 'page': return html`<iframe class="page-view" title=${s.name} src=${s.url} sandbox="allow-scripts allow-popups" referrerpolicy="no-referrer"></iframe>`
    case 'pdf': return html`<iframe class="page-view" title=${s.name} src=${s.url}></iframe>`
    case 'image': return html`<div class="image-view"><img src=${s.url} alt=${s.name}/></div>`
    case 'table': return html`<${Table} s=${s}/>`
    case 'doc': return html`<div class="doc-view"><${Markdown} text=${s.text}/>${s.cut && html`<p class="faint">太长了，只显示开头。</p>`}</div>`
    case 'text': return html`<pre class="text-view"><code>${s.text.length < 2e5 ? highlight(s.text, s.name.split('.').pop()) : s.text}</code></pre>`
  }
  return html`<div class="image-view"><p class="muted">这种文件在这里看不了。${store.host ? '用别的应用打开看看。' : ''}</p></div>`
}

// Peek 是预览窗。
export function Peek({ id, back, close }) {
  const [s, setS] = useState(null)
  useEffect(() => { act('openWork', { id }).then(r => r ? setS(r) : close()) }, [id])
  const leave = () => back ? set({ modal: back }) : close()
  const save = store.phone ? s && (s.url || id.startsWith('f:')) && html`<button onClick=${() => { if (!native('share', { url: s.url || '/files/' + id.slice(2), name: s.name })) toast('在手机应用里才能分享') }}>分享</button>` : id.startsWith('f:') && !store.host && html`<a class="button" href=${'/files/' + id.slice(2)} download=${s?.name}>下载</a>`
  return html`<${Modal} title=${s?.name || '成果'} onClose=${leave} size="peek" head=${html`<span class="peek-name">${back && html`<button class="tool" aria-label="回到成果列表" onClick=${leave}><${Icon} name="back" size=${16}/></button>`}<b title=${s?.name}>${s?.name || '正在打开…'}</b>${s && html`<small>${kinds[s.kind]} · ${size(s.size)}</small>`}<span class="spacer"></span>
      ${s && store.host && html`<button onClick=${() => act('launchWork', { id })}>用别的应用打开</button>`}${save}</span>`}>
    ${s ? html`<${Inside} s=${s}/>` : html`<div class="image-view"><p class="muted">正在打开…</p></div>`}
  </${Modal}>`
}

// Works 是成果列表。botId 给了就是它做的，chatId 给了就是这个会话里的。
export function Works({ botId = '', chatId = '', close }) {
  const [list, setList] = useState(null)
  const [only, setOnly] = useState('')
  useEffect(() => { act('works', { id: botId, chatId }).then(l => setList(Array.isArray(l) ? l : [])) }, [botId, chatId, store.state.tasks.length])
  const has = [...new Set((list || []).map(w => w.kind))]
  const shown = (list || []).filter(w => !only || w.kind === only)
  return html`<${Modal} title=${(botId ? name(botId) + '的' : '') + '成果'} onClose=${close} size="wide">
    ${has.length > 1 && html`<${Segments} label="类型" value=${only} onChange=${setOnly} options=${[['', '全部'], ...has.map(k => [k, kinds[k]])]}/>`}
    ${list?.length === 0 && html`<p class="blank">还没有。它做出来的网页、图片、文档、表格会列在这里。</p>`}
    <div class="works"><${Items} items=${shown} render=${w => html`<div class="work">
      <button class="work-main" onClick=${() => peek(w.id)}><span class="glyph"><${Icon} name=${workIcon(w.kind)} size=${18}/></span><span class="pack-name"><b title=${w.where || w.name}>${w.name}</b><small>${[!botId && name(w.botId), kinds[w.kind], time(w.at), w.where].filter(Boolean).join(' · ')}</small></span></button>
      ${w.msgId && html`<button class="tool" aria-label=${`在聊天里找到 ${w.name}`} data-tip="在聊天里找到" onClick=${() => { close(); jump({ chatId: w.chatId, seq: w.seq, id: w.msgId }) }}><${Icon} name="search" size=${16}/></button>`}
    </div>`}/></div>
  </${Modal}>`
}
