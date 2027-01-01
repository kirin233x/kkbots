// 任务和成员的状态，全应用只在这里判断一次。
// tone：run 正在做（蓝）、ask 等你（橙）、ok 完成（绿）、空是中性。
import { html } from '../vendor/preact-htm.js'
import { store } from './store.js'
import { Roll } from './motion.js'

// 正在做什么，用人话说。调应用自己的命令时不露命令行。
const chores = { create_task: '在派活', update_task: '在更新任务', list_tasks: '在看任务', remember: '在记下来', forget: '在忘掉一条', propose_common: '在提一条通识', ask_user: '在想怎么问你' }
export const plain = s => { const m = s?.match(/KKBOTS_BIN\S*\s+tool\s+(\w+)/); return m ? chores[m[1]] || '在想' : s?.startsWith('运行命令 ') ? '正在执行命令' : s }

export const liveRun = t => store.state.runs.find(r => r.taskId === t.id)
export const doing = r => store.display.process && plain(store.streams[r.id]?.activity || r.activity)

const asks = { permission: '等你授权', question: '想问你', timeout: '没做完', limit: '等你放行' }

export function taskState(t) {
  if (t.childStatus) return t.childStatus === 'doing'
    ? { key: 'doing', tone: 'run', text: '子任务进行中' }
    : t.childStatus === 'todo'
      ? { key: 'todo', tone: '', text: '子任务在排队' }
      : { key: 'waiting', tone: 'ask', text: '子任务等你' }
  const run = liveRun(t)
  const card = store.state.cards.find(k => k.taskId === t.id && k.kind !== 'review')
  if (card) return { key: 'waiting', tone: 'ask', text: card.title.startsWith('这次没跑成') ? '出错了' : asks[card.kind] || '等你决定' }
  if (run?.status === 'running') return { key: 'doing', tone: 'run', text: '进行中', now: doing(run), busy: true }
  if (run?.status === 'queued') return { key: 'todo', tone: '', text: '排队中' }
  if (run?.status === 'held') return { key: 'waiting', tone: 'ask', text: '等你放行' }
  switch (t.status) {
    case 'review': return { key: 'review', tone: 'ask', text: '等你验收' }
    case 'waiting': return { key: 'waiting', tone: 'ask', text: '等你决定' }
    case 'done': return t.dropped ? { key: 'dropped', tone: '', text: '没有采用' } : { key: 'done', tone: 'ok', text: '完成' }
    case 'doing': return { key: 'doing', tone: 'run', text: '进行中' }
  }
  return { key: 'todo', tone: '', text: t.note === '已停止' ? '已停止' : '待办' }
}

// Mark 用一个小圆表示进度：空圈、转圈、橙圈带点、实心对勾。不靠颜色也分得清。
export const Mark = ({ s }) => html`<span class=${`mark ${s.key}${s.busy ? ' busy' : ''}`} aria-hidden="true"><svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/><circle class="arc" cx="8" cy="8" r="6" pathLength="1"/><circle class="core" cx="8" cy="8" r="2.200"/><path d="M5.200 8.200l2 2 3.700-4.200" pathLength="1"/></svg></span>`

export const StateTag = ({ s, now = false }) => html`<span class=${'state ' + s.tone}><${Mark} s=${s}/><${Roll} text=${now && s.now || s.text}/></span>`

// 派活记录。新的带 taskId，早先的按编号认。
const line = /^(.+?) 建了任务 #(\d+)「([\s\S]*)」，交给 (.+)$/
export function dispatchOf(m) {
  const g = m.kind === 'notice' && m.text.match(line)
  if (!g) return null
  const matches = t => m.taskId ? t.id === m.taskId : t.num === +g[2]
  const t = store.state.tasks.find(t => t.chatId === m.chatId && (matches(t) || t.merged?.some(matches)))
  return { by: g[1], num: +g[2], title: t?.title || g[3], who: g[4], task: t, root: m.rootId || t?.rootId || '', creator: t?.creator }
}

// moodText 说出头像动作的意思，悬停和读屏用。
export const moodText = { think: '在想', work: '正在干活', wait: '等你点头', sleep: '在排队', idle: '空闲' }
