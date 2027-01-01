// 定时任务：列表、开关、编辑。
import { html, useState } from '../vendor/preact-htm.js'
import { store, set, act, bot, name, chat, toast } from './store.js'
import { Icon, Modal, Segments, Stepper, Toggle, confirm } from './ui.js'
import { Avatar } from './shape.js'
import { Items } from './motion.js'

const week = ['日', '一', '二', '三', '四', '五', '六']
const same = (a = [], b) => a.length === b.length && b.every(d => a.includes(d))
const work = [1, 2, 3, 4, 5]

export function when(r) {
  if (r.every) return `每 ${r.every} 小时`
  if (r.date) { const [, m, d] = r.date.split('-'); return `${+m}月${+d}日 ${r.time}，只做一次` }
  if (!r.days?.length || r.days.length === 7) return `每天 ${r.time}`
  if (same(r.days, work)) return `工作日 ${r.time}`
  return r.days.map(d => '周' + week[d]).join('、') + ' ' + r.time
}

// 固定钟点的前面已经写了几点，这里只说哪天。
function soon(t, clock) {
  const d = new Date(t), now = new Date()
  const days = Math.round((new Date(d).setHours(0, 0, 0, 0) - new Date(now).setHours(0, 0, 0, 0)) / 864e5)
  const hm = d.toTimeString().slice(0, 5)
  return (days === 0 ? '今天' : days === 1 ? '明天' : days < 7 ? `周${week[d.getDay()]}` : `${d.getMonth() + 1}月${d.getDate()}日`) + (clock ? ' ' + hm : '')
}

const edit = (c, r) => set({ modal: { type: 'routine', chatId: c.id, id: r?.id } })

export function Routines({ c }) {
  const list = (store.state.routines || []).filter(r => r.chatId === c.id)
  if (!list.length) return null
  return html`<section class="group" aria-label="定时"><h4>定时<span>${list.length}</span></h4>
    <${Items} items=${list} render=${r => html`<div class=${'routine' + (r.on ? '' : ' off')}>
      <button class="routine-main" onClick=${() => edit(c, r)} aria-label=${`修改定时「${r.title}」`}>
        <${Icon} name="clock" size=${16}/>
        <span><b>${r.title}</b><small>${when(r)} · ${bot(r.botId) ? name(r.botId) : '没有执行者'}${r.on && r.next ? ` · 下次${soon(r.next, r.every)}` : ''}</small></span>
      </button>
      <${Toggle} label=${`定时「${r.title}」`} on=${r.on} onChange=${yes => act('switchRoutine', { id: r.id, yes })}/>
    </div>`}/>
  </section>`
}

export const AddRoutine = ({ c }) => html`<button class="add" onClick=${() => edit(c)}><${Icon} name="clock" size=${16}/>新建定时</button>`

const pad = n => String(n).padStart(2, '0')

export function RoutineEditor({ chatId, id, close }) {
  const c = chat(chatId)
  const old = store.state.routines.find(r => r.id === id)
  const [form, setForm] = useState(() => {
    const d = new Date(Date.now() + 864e5)
    return { title: '', detail: '', botId: c?.leader || c?.members[0], time: '09:00', days: [], date: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`, every: 3, ...(old && { ...old, time: old.time || '09:00', days: old.days || [], every: old.every || 3 }) }
  })
  const [mode, setMode] = useState(!old ? 'day' : old.every ? 'hours' : old.date ? 'once' : !old.days?.length ? 'day' : same(old.days, work) ? 'work' : 'week')
  const [busy, setBusy] = useState(false)
  if (!c || id && !old) return null
  const put = patch => setForm(f => ({ ...f, ...patch }))
  const ready = form.title.trim() && (mode !== 'week' || form.days.length) && (mode === 'hours' || form.time)
  const save = async e => {
    e?.preventDefault()
    if (!ready || busy) return
    setBusy(true)
    const plan = mode === 'hours' ? { every: form.every } : { time: form.time, ...(mode === 'once' ? { date: form.date } : { days: mode === 'work' ? work : mode === 'week' ? form.days : [] }) }
    const ok = await act('saveRoutine', { routine: { id: id || '', chatId, botId: form.botId, title: form.title, detail: form.detail, ...plan } })
    setBusy(false)
    if (ok) { toast(id ? '已保存' : '定好了', 'ok'); close() }
  }
  const run = async () => { if (await act('runRoutine', { id })) { toast('开始做了', 'ok'); close() } }
  const remove = async () => {
    if (await confirm('删除定时', `删除「${old.title}」？已经做过的任务保留。`, '删除', true) && await act('deleteRoutine', { id })) close()
  }
  return html`<${Modal} title=${id ? '修改定时' : '新建定时'} onClose=${close} size="wide" footer=${html`
      ${id && html`<button class="quiet danger-text" onClick=${remove}>删除</button><button class="quiet" onClick=${run}>现在做一次</button>`}
      <span class="spacer"></span><button onClick=${close}>取消</button><button class="primary" disabled=${!ready || busy} onClick=${save}>保存</button>`}>
    <form class="routine-form" onSubmit=${save}>
      <input class="bare lead" autofocus placeholder="到点要做什么" aria-label="到点要做什么" value=${form.title} onInput=${e => put({ title: e.target.value })}/>
      <textarea class="bare" rows="3" placeholder="具体要求：看哪里、写成什么样、发给谁（选填）" aria-label="具体要求" value=${form.detail} onInput=${e => put({ detail: e.target.value })}></textarea>
      <div class="rows">
        ${c.members.length > 1 && html`<div class="set"><span>交给</span><div class="pick-one">${c.members.filter(bot).map(m => html`<button type="button" key=${m} aria-pressed=${m === form.botId} title=${'交给' + name(m)} onClick=${() => put({ botId: m })}><${Avatar} id=${m} size=${24}/>${m === form.botId && html`<span>${name(m)}</span>`}</button>`)}</div></div>`}
        <div class="set"><span>什么时候</span><${Segments} label="什么时候" value=${mode} onChange=${setMode} options=${[['day', '每天'], ['work', '工作日'], ['week', '每周'], ['hours', '每隔几小时'], ['once', '只做一次']]}/></div>
        ${mode === 'week' && html`<div class="set"><span>星期</span><div class="days">${[1, 2, 3, 4, 5, 6, 0].map(d => html`<button type="button" key=${d} aria-pressed=${form.days.includes(d)} aria-label=${'周' + week[d]} onClick=${() => put({ days: form.days.includes(d) ? form.days.filter(x => x !== d) : [...form.days, d] })}>${week[d]}</button>`)}</div></div>`}
        ${mode === 'once' && html`<label class="set"><span>日期</span><input type="date" value=${form.date} onInput=${e => put({ date: e.target.value })}/></label>`}
        ${mode === 'hours' ? html`<div class="set"><span>间隔<small>小时</small></span><${Stepper} label="间隔" value=${form.every} max=${168} onChange=${every => put({ every })}/></div>`
          : html`<label class="set"><span>时间</span><input type="time" value=${form.time} onInput=${e => put({ time: e.target.value })}/></label>`}
      </div>
      <p class="faint">应用开着才会做，关掉窗口没关系。错过了，12 小时内打开会补一次。</p>
      <button type="submit" hidden></button>
    </form>
  </${Modal}>`
}
