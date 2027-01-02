// 群聊顶部的工作摘要和点开后的侧栏。完整日志仍由用户点开后单独读取。
import { html, useEffect, useState } from '../vendor/preact-htm.js'
import { store, set, jump, name } from './store.js'
import { Avatar } from './shape.js'
import { Icon } from './ui.js'
import { Mark } from './status.js'
import { duration, groupActivity } from './activity.js'

// 顶栏和面板共用秒钟，跨过 2 分钟、5 分钟阈值时一起切换状态。
const ticks = new Set()
let timer
function useActivity(c, panel = false) {
  const [, tick] = useState(0)
  const now = Date.now()
  const data = groupActivity(c, store, now)
  const timed = panel ? !!data.main : data.show && store.online
  useEffect(() => {
    if (!timed) return
    ticks.add(tick)
    if (ticks.size === 1) timer = setInterval(() => ticks.forEach(fn => fn(n => n + 1)), 1000)
    return () => { ticks.delete(tick); if (!ticks.size) clearInterval(timer) }
  }, [timed])
  return { ...data, now }
}

const glyph = { watch: 'bell', done: 'check', wait: 'clock', error: 'info', quiet: 'clock', idle: 'clock' }

export function ActivityButton({ c }) {
  const { show, tone, caption, short, active } = useActivity(c)
  const open = store.panel === 'activity'
  if (!show && !open) return null
  return html`<button class=${'work-summary ' + (tone || 'idle')} aria-label=${'工作动态，' + (caption || '暂无工作')} aria-expanded=${open}
    data-active=${active} title=${caption || '工作动态'} onClick=${() => set({ panel: open ? null : 'activity' })}>
    ${tone === 'run' ? html`<span class="work-wave" aria-hidden="true"><i/><i/><i/><i/></span>` : html`<${Icon} name=${glyph[tone] || 'pulse'} size=${15}/>`}
    <span class="work-caption">${caption || '工作动态'}</span><span class="work-short">${short || '动态'}</span><${Icon} name="right" size=${13}/>
  </button>`
}

const clock = n => new Date(n).toTimeString().slice(0, 8)
const showCard = card => {
  set({ panel: null })
  jump(card)
}
const showLog = r => set({ modal: { type: 'log', runId: r.id, live: !r.ended } })

function Member({ row, title }) {
  const { id, tone, label, run, card, task } = row
  const click = !store.online ? null : card ? () => showCard(card)
    : task ? () => set({ panel: 'tasks', task: task.id })
    : run?.started && store.display.process ? () => showLog(run) : null
  const tip = card ? row.action : task ? '查看任务' : '查看执行日志'
  const Tag = click ? 'button' : 'div'
  return html`<${Tag} class=${'work-member ' + tone} onClick=${click} title=${click ? tip : undefined}>
    <${Avatar} id=${id} size=${30}/>
    <span class="work-person"><b>${name(id)}</b><span class="work-state">
      ${tone === 'run' ? html`<${Mark} s=${{ key: 'doing', busy: true }}/>` : html`<${Icon} name=${glyph[tone]} size=${14}/>`}${label}
    </span></span>
    ${row.note && row.note !== title && html`<span class="work-note">${row.note}</span>`}
  </${Tag}>`
}

function History({ history, collapsed }) {
  const [open, toggle] = useState(!collapsed)
  return html`<section class="work-history">
    <button aria-expanded=${open} onClick=${() => toggle(!open)}>活动记录<${Icon} name="right" size=${14}/></button>
    ${open && html`<ol>${history.map(e => html`<li key=${e.time + e.text}><span>${e.text}</span><time>${clock(e.time)}</time></li>`)}</ol>`}
  </section>`
}

function timing(row, now) {
  const started = Date.parse(row.run.started || row.run.created)
  if (row.card) return '已等待 ' + duration(now - row.last)
  if (row.run.ended) return '用时 ' + duration(row.last - started) + ' · ' + clock(row.last) + ' 结束'
  if (!row.run.started) return '已等待 ' + duration(now - started)
  const ago = now - row.last
  const detail = row.tone === 'quiet' ? duration(ago) + ' 无新进展' : ago < 2000 ? '刚刚更新' : '最近进展 ' + duration(ago) + '前'
  return '已用 ' + duration(now - started) + ' · ' + detail
}

export function ActivityPanel({ c }) {
  const { main, rows, history, tone, title, now } = useActivity(c, true)
  const offline = !store.online
  const warning = offline || main?.card || main?.hint
  return html`<aside class="panel work-panel" aria-label="工作动态"><div class="panel-in">
    <header class="top"><${Icon} name="pulse" size=${17}/><h2>工作动态</h2><span class="spacer"/>
      <button class="tool" aria-label="收起" onClick=${() => set({ panel: null })}><${Icon} name="close"/></button>
    </header>
    <div class=${'panel-body work-body ' + tone}>
      ${!main && !offline && html`<p class="work-empty">当前没有进行中的工作</p>`}
      ${main && html`<h3 title=${title}>${title}</h3><p class="work-time">${offline ? '以下为断开前的状态' : timing(main, now)}</p>
        <div class="work-people">${rows.map(row => html`<${Member} row=${row} title=${title} key=${row.id}/>`)}</div>`}
      ${warning && html`<div class="work-alert">
        <b>${offline ? '连接中断' : main.card ? main.card.title : '还在等待新进展'}</b>
        ${(offline || main.hint) && html`<p>${offline ? '正在重新连接，暂时无法确认执行状态。' : main.hint}</p>`}
        ${!offline && main.card && html`<button onClick=${() => showCard(main.card)}>${main.action}<${Icon} name="right" size=${14}/></button>`}
        ${!offline && main.hint && store.display.process && html`<button onClick=${() => showLog(main.run)}>查看执行日志<${Icon} name="right" size=${14}/></button>`}
      </div>`}
      ${store.display.process && history.length > 0 && html`<${History} key=${main.root || main.run.id || main.id} history=${history} collapsed=${!!warning}/>`}
    </div>
  </div></aside>`
}
