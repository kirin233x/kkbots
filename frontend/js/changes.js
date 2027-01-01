// 任务改了哪些文件，点开看差异，在这里就能决定要不要。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act } from './store.js'
import { Icon, Modal, confirm } from './ui.js'
import { Glide, useAutoHeight } from './motion.js'
import { Reply } from './cards.js'

const kinds = { A: '新增', M: '修改', D: '删除', R: '改名' }

// 几轮改动里同一个文件可能出现几次，逐段列。
const filesOf = t => (t.changes || []).flatMap((c, index) => (c.files || []).map(f => ({ ...f, index, dir: c.dir, key: index + ':' + f.path, open: !!c.after })))
const extra = t => (t.changes || []).reduce((n, c) => n + (c.more || 0), 0)
const sum = (files, k) => files.reduce((n, f) => n + f[k], 0)

const Count = ({ add, del }) => html`<span class="count">${add > 0 && html`<i class="plus">+${add}</i>`}${del > 0 && html`<i class="less">−${del}</i>`}</span>`

function Name({ path }) {
  const i = path.lastIndexOf('/')
  return html`<span class="file-name" title=${path}>${i >= 0 && html`<span class="in">${path.slice(0, i + 1)}</span>`}<b>${path.slice(i + 1)}</b></span>`
}

const show = (t, key) => set({ modal: { type: 'changes', taskId: t.id, key } })

// Changed 是卡片和任务里的文件清单。
export function Changed({ t, limit = 4 }) {
  const files = filesOf(t)
  if (!files.length) return t.changed && t.status === 'review' ? html`<p class="muted no-files">没有记到文件改动，可以看过程确认。</p>` : null
  const more = files.length - limit + extra(t)
  const open = files.some(f => f.open)
  return html`<div class="changed">
    <div class="changed-head"><span>改了 ${files.length + extra(t)} 个文件</span><${Count} add=${sum(files, 'add')} del=${sum(files, 'del')}/></div>
    ${files.slice(0, limit).map(f => html`<button key=${f.key} class="file" disabled=${!open} aria-label=${`${kinds[f.status] || '修改'} ${f.path}，看差异`} onClick=${() => show(t, f.key)}>
      <span class=${'kind k' + f.status} aria-hidden="true"></span><${Name} path=${f.path}/><${Count} add=${f.add} del=${f.del}/></button>`)}
    ${more > 0 && (open ? html`<button class="file rest" onClick=${() => show(t)}>还有 ${more} 个</button>` : html`<p class="file rest">还有 ${more} 个</p>`)}
  </div>`
}

// discard 先说清楚会退回什么。
export async function discard(t) {
  const n = filesOf(t).length + extra(t)
  const mixed = (t.changes || []).some(c => c.mixed)
  const text = t.copy ? '改动都在独立副本里，删掉副本就行，你的目录不受影响。'
    : `把这 ${n} 个文件退回改之前的样子，你后来自己改的会保留。${mixed ? '期间别的成员也在改同一个目录，可能会一起退回。' : ''}`
  if (await confirm('不要这次的改动', text, '不要了', true)) return act('discardTask', { id: t.id })
}

// 把差异拆成行，带上行号。
function parse(text) {
  const out = []
  let a = 0, b = 0
  for (const line of text.split('\n')) {
    const m = line.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)/)
    if (m) {
      a = +m[1]; b = +m[2]
      if (out.length || a > 1 || b > 1) out.push({ kind: 'gap', text: m[3] })
    } else if (line[0] === '+') out.push({ kind: 'add', b: b++, text: line.slice(1) })
    else if (line[0] === '-') out.push({ kind: 'del', a: a++, text: line.slice(1) })
    else if (line[0] === ' ') out.push({ kind: '', a: a++, b: b++, text: line.slice(1) })
    else if (line && line[0] !== '\\') out.push({ kind: 'gap', text: line })
  }
  return out
}

function Patch({ t, file }) {
  const [out, setOut] = useState(null)
  useEffect(() => {
    let gone = false
    setOut(null)
    act('diff', { id: t.id, before: file.index, file: file.path }).then(r => { if (!gone) setOut(r || { failed: true }) })
    return () => { gone = true }
  }, [t.id, file.key, t.changes?.[file.index]?.after])
  if (!out) return html`<p class="blank">正在读…</p>`
  if (out.failed) return html`<p class="blank">读不出来。</p>`
  if (file.binary) return html`<p class="blank">不是文字文件，没法逐行比较。</p>`
  const lines = parse(out.text)
  if (!lines.length) return html`<p class="blank">${file.status === 'R' ? '只改了名字，内容没变。' : '内容没有变化。'}</p>`
  return html`<table class="patch"><tbody>${lines.map((l, i) => l.kind === 'gap'
    ? html`<tr key=${i} class="gap-line"><td colspan="3">${l.text || '⋯'}</td></tr>`
    : html`<tr key=${i} class=${l.kind && l.kind + '-row'}><td class="no">${l.a ?? ''}</td><td class="no">${l.b ?? ''}</td><td class="src"><span class="sign">${l.kind === 'add' ? '+' : l.kind === 'del' ? '−' : ''}</span>${l.text || ' '}</td></tr>`)}</tbody></table>`
}

// Changes 是看差异的窗口。
export function Changes({ taskId, first, close }) {
  const t = store.state.tasks.find(x => x.id === taskId)
  const files = t ? filesOf(t).filter(f => f.open) : []
  const [key, setKey] = useState(first || files[0]?.key)
  const [rejecting, setRejecting] = useState(false)
  const list = useRef()
  const view = useRef()
  const foot = useRef()
  useAutoHeight(foot)
  const gone = !files.length
  // 处理完了，或者打回去重做了，窗口自己关掉。
  useEffect(() => { if (gone) close() }, [gone])
  useEffect(() => { view.current?.scrollTo(0, 0) }, [key])
  if (gone) return null
  const file = files.find(f => f.key === key) || files[0]
  const move = e => {
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (!step) return
    e.preventDefault()
    const next = files[(files.indexOf(file) + step + files.length) % files.length]
    setKey(next.key)
    requestAnimationFrame(() => list.current?.querySelector('[data-on="true"]')?.focus())
  }
  const dirs = new Set(files.map(f => f.dir)).size
  return html`<${Modal} title="改了什么" onClose=${close} size="changes" head=${html`<h2>${t.title}</h2>`} footer=${html`<div class="foot-in" ref=${foot}>
      ${rejecting ? html`<${Reply} focus=${true} placeholder="哪里不行？会带着这句话接着改" action="打回" danger=${true} onSend=${async text => { if (await act('rejectTask', { id: t.id, text })) close() }} onCancel=${() => setRejecting(false)}/>`
      : html`<div class="actions">${t.status === 'review' && html`<button class="primary" disabled=${t.merging} onClick=${() => act('approveTask', { id: t.id })}>${t.merging ? '正在合并…' : '通过'}</button>
        <button disabled=${t.merging} onClick=${() => setRejecting(true)}>打回</button>`}
        <button class="quiet" disabled=${t.merging} onClick=${() => discard(t)}>不要了</button>
        <span class="spacer"></span>
        <span class="faint where">${t.copy ? '在独立副本里，通过后合进你的目录' : '已经改在你的目录里'}</span></div>`}</div>`}>
    <div class="files" ref=${list} role="listbox" aria-label="改动的文件" onKeyDown=${move}><${Glide}/>
      ${files.map(f => html`<button key=${f.key} role="option" aria-selected=${f === file} data-on=${f === file} tabindex=${f === file ? 0 : -1} onClick=${() => setKey(f.key)} title=${dirs > 1 ? f.dir + '/' + f.path : f.path}>
        <span class=${'kind k' + f.status} title=${kinds[f.status]}></span><${Name} path=${f.path}/><${Count} add=${f.add} del=${f.del}/></button>`)}
      ${extra(t) > 0 && html`<p class="faint">还有 ${extra(t)} 个没列出来</p>`}
    </div>
    <div class="patch-box" ref=${view} tabindex="0" aria-label=${file.path + ' 的差异'}>
      <div class="patch-head"><span>${kinds[file.status]}</span><code>${file.old ? file.old + ' → ' : ''}${file.path}</code></div>
      <${Patch} t=${t} file=${file}/>
    </div>
  </${Modal}>`
}
