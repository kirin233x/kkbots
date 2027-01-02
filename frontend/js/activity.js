// 群聊工作动态。一个成员只计一次；计时从后端的动作算，切换话题、刷新都不重置。
const asks = {
  permission: ['等待授权', '等你确认后再继续。', '查看授权'],
  limit: ['等待放行', '已到这轮互相点名的上限。', '查看请求'],
  question: ['等待答复', '还有一个问题需要你回答。', '查看问题'],
  review: ['等待验收', '成果已提交，等待你验收。', '查看成果'],
  timeout: ['执行中断', '这轮执行已停止，可以在原消息里查看原因。', '查看详情'],
}

const activities = {
  '回复': '正在回复', '运行命令': '正在执行命令', '修改文件': '正在修改文件',
  '查看': '正在查看文件', '搜索文件': '正在搜索文件', '搜索网页': '正在搜索网页',
  '看网页': '正在查看网页', '使用工具': '正在使用工具', '收到工具结果': '正在处理工具结果',
  '请求授权': '已请求授权', '已获授权': '已获授权', '操作被拒绝': '上一步未获允许', '更新进度': '已更新任务进度',
}
const at = t => Date.parse(t) || 0
const compact = text => text?.replace(/\s+/g, ' ').trim()
export const duration = ms => {
  const s = Math.max(0, Math.floor(ms / 1000))
  if (s < 60) return s + ' 秒'
  if (s < 3600) return Math.floor(s / 60) + ' 分' + (s % 60 ? ' ' + s % 60 + ' 秒' : '钟')
  return Math.floor(s / 3600) + ' 小时 ' + Math.floor(s / 60) % 60 + ' 分钟'
}

function status(run, card, task, steps, now, detail) {
  if (card) {
    const [label, note, action] = asks[card.kind]
    return { tone: card.kind === 'timeout' ? 'error' : 'wait', label, note, action, card, last: at(card.at) }
  }
  if (run.ended) {
    const stopped = run.status === 'stopped', failed = run.status === 'failed'
    const label = failed ? '执行中断' : stopped ? '已停止' : task?.status === 'done' && !task.childStatus ? '已完成' : '本轮结束'
    return { tone: failed ? 'error' : stopped ? 'idle' : 'done', label, last: at(run.ended) }
  }
  if (run.status !== 'running') {
    const note = at(run.after) > now ? '稍后自动重试' : '等待开始执行'
    return { tone: 'idle', label: run.status === 'held' ? '等待放行' : '等待启动', note, last: at(run.created) }
  }
  const step = steps.at(-1)
  const last = at(step?.at || run.started || run.created)
  const quiet = now - last
  const progress = detail && activities[step?.action]
  if (quiet >= 120000) {
    return { tone: 'quiet', label: '暂无进展', last,
      note: progress ? '上次动态 · ' + progress : '暂未收到新输出',
      hint: quiet >= 300000 ? '已超过 5 分钟没有新输出，建议检查执行情况。' : '长时间操作可能暂时没有输出。收到新进展后会自动更新。' }
  }
  const note = detail && step?.action === '更新进度' && compact(task?.note)
  return { tone: 'run', label: '执行中', last, note: note || progress || (run.kind === 'report' ? '正在汇总进展' : task?.title) }
}

// 短暂的插话和跟进不应覆盖原工作。阻塞中的卡片要能从这里直接找到。
export function groupActivity(c, { state, streams, messages, display, online }, now = Date.now()) {
  const here = x => x.chatId === c.id
  const runs = state.runs.filter(here)
  const cards = state.cards.filter(k => here(k) && asks[k.kind])
  const members = new Map(state.bots.map(b => [b.id, b.name]))
  const work = [], watchers = new Map(), events = new Map(), seen = new Set()
  const desc = id => members.get(id) || '成员'
  const record = (time, text) => { if (time) events.set(time + text, { time, text }) }
  const watch = (id, target, time) => {
    if (!id || id === target || !c.members.includes(id) || !members.has(id)) return
    if (!watchers.has(id)) watchers.set(id, new Set())
    watchers.get(id).add(target)
    record(at(time), desc(id) + ' 开始跟进')
  }
  function add(r, card) {
    const run = r || {}
    const id = run.botId || card.botId
    const taskId = run.taskId || card?.taskId
    const task = taskId && state.tasks.find(t => t.id === taskId && here(t))
    const steps = run.steps || streams[run.id]?.steps || []
    const root = run.rootId || card?.rootId
    const original = messages[c.id]?.find(m => m.id === root && m.sender === 'user')
    const title = task?.title || compact(original?.text)?.replace(/^(@\S+\s+)+/u, '')
    const row = { id, task, run, root, title, ...status(run, card, task, steps, now, display.process) }
    work.push(row)
    if (card) seen.add(card.id)
    if (original) record(at(original.created), '收到群聊请求')
    record(at(run.started), desc(id) + ' 开始处理')
    if (run.id && !run.ended) {
      if (run.watcher === c.leader) watch(run.watcher, id, run.watchedAt)
      if (task?.creator !== run.watcher) watch(task?.creator, id, task?.created)
    }
    if (display.process) for (const step of steps) {
      if (activities[step.action]) record(at(step.at), desc(id) + ' ' + (step.action === '查看' ? '查看文件' : step.action))
    }
    if (card || run.ended || run.status === 'queued') record(row.last, desc(id) + ' ' + row.label)
  }

  for (const r of runs) {
    const card = cards.find(k => k.runId === r.id || k.kind === 'limit' && r.status === 'held' && k.rootId === r.rootId)
    if (!card && (r.kind === 'aside' && runs.some(t => t.botId === r.botId && t.kind !== 'aside') ||
        r.following?.some(id => runs.some(t => t.botId === id && t.watcher === r.botId)))) continue
    add(r, card)
  }
  for (const card of cards) if (!seen.has(card.id)) add(null, card)

  const active = work.length > 0
  if (!active) {
    const recent = (state.recent || []).filter(r => here(r) && now - at(r.ended) < 120000)
    const last = recent.at(-1)
    if (last) for (const r of recent) {
      if (r === last || last.rootId && r.rootId === last.rootId) add(r)
    }
  }
  const rank = { error: 0, wait: 1, quiet: 2, run: 3, idle: 4, done: 5 }
  work.sort((a, b) => rank[a.tone] - rank[b.tone] || (a.tone === 'quiet' ? a.last - b.last : b.last - a.last))
  const byMember = new Map()
  for (const row of work) if (!byMember.has(row.id)) byMember.set(row.id, row)
  const rows = [...byMember.values()]
  const main = work[0]
  for (const [id, targets] of watchers) {
    if (!rows.some(r => r.id === id)) rows.push({ id, tone: 'watch', label: '跟进中', note: '等待 ' + [...targets].map(desc).join('、') + ' 的结果' })
  }
  const running = rows.filter(r => r.tone === 'run').length
  const following = rows.filter(r => r.tone === 'watch').length
  const pending = rows.filter(r => r.tone === 'idle' && !r.run.ended).length
  let caption = main?.label
  if (main?.tone === 'run') caption = [running + ' 人执行中', following && following + ' 人跟进', pending && pending + ' 人待启动'].filter(Boolean).join(' · ')
  if (main?.tone === 'quiet') caption = Math.floor((now - main.last) / 60000) + ' 分钟无新进展'
  if (!online) caption = '连接中断'
  const recentAt = active ? 0 : Math.max(0, ...work.map(r => r.last))
  const keys = new Set(work.map(r => r.task?.id || r.root || r.id))
  // 来自 Go 的纳秒时间转成毫秒后可能相同，此时后一个动作排在前面。
  const history = [...events.values()].reverse().sort((a, b) => b.time - a.time).slice(0, 12)
  const short = !online ? caption : main?.tone === 'run'
    ? (following ? '执行 ' + running + ' · 跟进 ' + following : running + ' 人执行中') : main?.label
  return {
    rows, main, active, caption, short, history,
    tone: online ? main?.tone : 'error',
    title: keys.size > 1 ? keys.size + ' 项工作' : main?.title || '群聊请求',
    show: !online || active || !!recentAt && now - recentAt < 6000,
  }
}
