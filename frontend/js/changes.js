// 任务改了哪些文件，点开看差异，在这里就能决定要不要。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act, setNotes } from './store.js'
import { Icon, Modal, confirm } from './ui.js'
import { Glide, useAutoHeight, useFocus } from './motion.js'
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
  const text = t.trusted ? `把这 ${n} 个文件退回合进来之前的样子，你后来自己改的会保留。`
    : t.copy ? '改动都在独立副本里，删掉副本就行，你的目录不受影响。'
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

const where = n => `${n.side === 'old' ? '改前' : ''}第 ${n.from === n.to ? n.from : `${n.from}–${n.to}`} 行`

// review 把逐行批注拼成给 bot 看的话。带上原文，行号对不上时也找得到。
function review(notes, text) {
  const list = notes.map((n, i) => `${i + 1}. ${n.path} ${where(n)}\n${n.code.split('\n').map(l => '   > ' + l).join('\n')}\n   ${n.text.replace(/\n/g, '\n   ')}`)
  return [text.trim(), '逐行意见（逐条改，做完逐条说明）：\n' + list.join('\n')].filter(Boolean).join('\n\n')
}

const noted = t => store.notes[t.id] || []

// 三个地方都能打回和通过（差异窗口、聊天卡片、任务面板），写好的逐行意见都要带上。
export const rejectWith = t => {
  const n = noted(t).length
  return { placeholder: n ? '再总的说一句（可以不写）' : '哪里不行？会带着这句话接着改', action: n ? `打回，带上 ${n} 条意见` : '打回' }
}

export async function reject(t, text) {
  const notes = noted(t)
  if (!await act('rejectTask', { id: t.id, text: notes.length ? review(notes, text) : text })) return false
  setNotes(t.id, [])
  return true
}

export async function approve(t) {
  const n = noted(t).length
  if (n && !await confirm('还有意见没发出去', `写了 ${n} 条意见。通过的话，这些意见会丢掉。`, '还是通过', true)) return
  if (await act('approveTask', { id: t.id })) setNotes(t.id, [])
}

function NoteBox({ note, onSave, onCancel }) {
  const [text, setText] = useState(note.text || '')
  const field = useFocus()
  const save = () => text.trim() ? onSave(text.trim()) : onCancel()
  return html`<div class="note-box"><textarea rows="2" ref=${field} placeholder="这里哪不对、想怎么改" aria-label=${where(note) + '的意见'} value=${text} onInput=${e => setText(e.target.value)}
      onKeyDown=${e => {
        if (e.isComposing || e.keyCode === 229) return
        if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); save() }
        if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onCancel() }
      }}></textarea>
    <div><small>${where(note)}</small><span class="spacer"></span><button class="quiet" onClick=${onCancel}>取消</button><button class="primary" onClick=${save}>记下</button></div></div>`
}

function Patch({ t, file }) {
  const [out, setOut] = useState(null)
  const [draft, setDraft] = useState(null) // 正在写的那条
  const anchor = useRef(null)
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
  const can = t.status === 'review'
  const all = store.notes[t.id] || []
  const mine = all.filter(n => n.key === file.key)
  const spot = l => l.kind === 'del' ? ['old', l.a] : ['new', l.b]
  // 点一行写意见；按住 Shift 再点另一行，选中中间这一段。
  const pick = (l, e) => {
    const [side, n] = spot(l)
    const from = e.shiftKey && anchor.current?.side === side ? anchor.current.n : n
    anchor.current = { side, n: from }
    const [a, b] = [Math.min(from, n), Math.max(from, n)]
    const code = lines.filter(x => x.kind !== 'gap' && spot(x)[0] === side && spot(x)[1] >= a && spot(x)[1] <= b).map(x => x.text).join('\n')
    setDraft({ id: Date.now() + '', key: file.key, path: file.path, side, from: a, to: b, code, text: draft?.text || '' })
  }
  const put = text => {
    setNotes(t.id, [...all.filter(n => n.id !== draft.id), { ...draft, text }])
    setDraft(null)
  }
  const after = l => {
    const [side, n] = spot(l)
    const here = x => x.side === side && x.to === n
    return [...mine.filter(x => here(x) && x.id !== draft?.id).map(x => html`<tr key=${'n' + x.id} class="note-row"><td colspan="3"><div class="note-in"><button class="note-text" aria-label="改这条意见" onClick=${() => setDraft(x)}><small>${where(x)}</small>${x.text}</button><button class="tool" aria-label="删掉这条意见" onClick=${() => setNotes(t.id, all.filter(y => y.id !== x.id))}><${Icon} name="close" size=${14}/></button></div></td></tr>`),
      draft && here(draft) && html`<tr key=${'d' + draft.id} class="note-row"><td colspan="3"><${NoteBox} key=${draft.id} note=${draft} onSave=${put} onCancel=${() => setDraft(null)}/></td></tr>`]
  }
  const marked = l => { const [side, n] = spot(l); return [...mine, draft].some(x => x && x.side === side && n >= x.from && n <= x.to) }
  return html`<table class=${'patch' + (can ? ' can' : '')}><tbody>${lines.map((l, i) => l.kind === 'gap'
    ? html`<tr key=${i} class="gap-line"><td colspan="3">${l.text || '⋯'}</td></tr>`
    : html`<tr key=${i} class=${[l.kind && l.kind + '-row', marked(l) && 'marked'].filter(Boolean).join(' ')}><td class="no">${l.a ?? ''}</td><td class="no">${can ? html`<button class="line-no" aria-label=${`给${l.kind === 'del' ? '改前' : ''}第 ${spot(l)[1]} 行写意见`} onClick=${e => pick(l, e)}>${l.b ?? ''}</button>` : l.b ?? ''}</td><td class="src"><span class="sign">${l.kind === 'add' ? '+' : l.kind === 'del' ? '−' : ''}</span>${l.text || ' '}</td></tr>${can && after(l)}`)}</tbody></table>`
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
  const notes = store.notes[t.id] || []
  const send = async text => { if (await reject(t, text)) close() }
  return html`<${Modal} title="改了什么" onClose=${close} size="changes" head=${html`<h2>${t.title}</h2>`} footer=${html`<div class="foot-in" ref=${foot}>
      ${rejecting ? html`<${Reply} focus=${true} ...${rejectWith(t)} danger=${true} onSend=${send} onCancel=${() => setRejecting(false)}/>`
      : html`<div class="actions">${t.status === 'review' && html`<button class="primary" disabled=${t.merging} onClick=${() => approve(t)}>${t.merging ? '正在合并…' : '通过'}</button>
        <button disabled=${t.merging} onClick=${() => setRejecting(true)}>${notes.length ? `打回（${notes.length} 条意见）` : '打回'}</button>`}
        <button class="quiet" disabled=${t.merging} onClick=${() => discard(t)}>不要了</button>
        <span class="spacer"></span>
        <span class="faint where">${t.status === 'review' && !notes.length ? '点行号写意见 · ' : ''}${t.copy ? '在独立副本里，通过后合进你的目录' : '已经改在你的目录里'}</span></div>`}</div>`}>
    <div class="files" ref=${list} role="listbox" aria-label="改动的文件" onKeyDown=${move}><${Glide}/>
      ${files.map(f => html`<button key=${f.key} role="option" aria-selected=${f === file} data-on=${f === file} tabindex=${f === file ? 0 : -1} onClick=${() => setKey(f.key)} title=${dirs > 1 ? f.dir + '/' + f.path : f.path}>
        <span class=${'kind k' + f.status} title=${kinds[f.status]}></span><${Name} path=${f.path}/>${notes.some(n => n.key === f.key) && html`<span class="needs" title="意见">${notes.filter(n => n.key === f.key).length}</span>`}<${Count} add=${f.add} del=${f.del}/></button>`)}
      ${extra(t) > 0 && html`<p class="faint">还有 ${extra(t)} 个没列出来</p>`}
    </div>
    <div class="patch-box" ref=${view} tabindex="0" aria-label=${file.path + ' 的差异'}>
      <div class="patch-head"><span>${kinds[file.status]}</span><code>${file.old ? file.old + ' → ' : ''}${file.path}</code></div>
      <${Patch} t=${t} file=${file}/>
    </div>
  </${Modal}>`
}
