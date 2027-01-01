// 记忆整理：上次整理了什么、撤销、现在整理。
import { html, useState } from '../vendor/preact-htm.js'
import { store, act, toast } from './store.js'
import { time } from './ui.js'

const lines = s => (s || '').split('\n').map(l => l.trim()).filter(l => l && !l.startsWith('#'))

export function Upkeep({ id, files, dirty, reload }) {
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(false)
  const t = files?.tidied
  if (!t) return null
  const done = t.at && !t.at.startsWith('0001')
  const before = lines(t.before), after = lines(files.memory)
  const added = after.filter(l => !before.includes(l)), gone = before.filter(l => !after.includes(l))
  const working = busy || t.busy
  const tidy = async () => {
    setBusy(true)
    const out = await act('tidy', { id })
    setBusy(false)
    if (out) { toast(out.at !== t.at ? '整理好了' : '没什么要整理的', 'ok'); setOpen(out.at !== t.at) }
    reload()
  }
  const undo = async () => { if (await act('undoTidy', { id })) { toast('退回整理之前了', 'ok'); setOpen(false); reload() } }
  return html`<div class="upkeep">
    <div class="upkeep-head"><span>${working ? '正在整理…' : done ? `${time(t.at)} 整理过` : store.state.settings.noUpkeep ? '不会自动整理' : '每天夜里闲下来时自动整理'}</span>
      ${done && !working && (added.length || gone.length) > 0 && html`<button type="button" class="quiet" aria-expanded=${open} onClick=${() => setOpen(!open)}>${open ? '收起' : '改了什么'}</button>`}
      ${t.undo && !dirty && !working && html`<button type="button" class="quiet" onClick=${undo}>撤销</button>`}
      <button type="button" disabled=${working || dirty} title=${dirty ? '先保存或取消刚才的修改' : undefined} onClick=${tidy}>现在整理</button></div>
    ${t.problem && !working && html`<p class="muted">上次没整理成：${t.problem}</p>`}
    ${open && html`<div class="upkeep-diff">${gone.map(l => html`<p class="less">${l.replace(/^- /, '')}</p>`)}${added.map(l => html`<p class="plus">${l.replace(/^- /, '')}</p>`)}</div>`}
  </div>`
}
