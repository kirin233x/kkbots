import assert from 'node:assert/strict'
import test from 'node:test'
import { groupActivity } from '../../frontend/js/activity.js'

const start = Date.parse('2026-01-02T10:00:00Z')
const date = s => new Date(start + s * 1000).toISOString()
const c = { id: 'g', leader: 'm', members: ['m', 'd', 'a'] }
const run = { id: 'r', botId: 'd', chatId: 'g', rootId: 'u', kind: 'chat', created: date(0), started: date(1), status: 'running' }

function setup() {
  const data = {
    online: true, display: { process: true },
    state: {
      runs: [{ ...run }], cards: [], tasks: [],
      bots: [{ id: 'm', name: '主管' }, { id: 'd', name: '开发' }, { id: 'a', name: '助理' }],
    },
    streams: { r: { steps: [{ action: '运行命令', at: date(10) }] } },
    messages: { g: [{ sender: 'user', id: 'u', text: '@开发 查一下', created: date(0) }] },
  }
  return { ...data, data, view: seconds => groupActivity(c, data, start + seconds * 1000) }
}

test('跟进、临时插话和其他话题都不算重复执行，也不会刷新原工作的时间', () => {
  const { state, view, streams } = setup()
  Object.assign(state.runs[0], { watcher: 'm', watchedAt: date(125) })
  state.runs.push({ ...run, id: 'aside', kind: 'aside', started: date(129) },
    { ...run, id: 'leader', botId: 'm', following: ['d'] },
    { ...run, id: 'topic', botId: 'a', chatId: 'g2' })
  assert.equal(view(129).caption, '1 人执行中 · 1 人跟进')
  assert.equal(view(129).title, '查一下')
  assert.equal(view(130).tone, 'quiet')
  assert.equal(view(130).main.last, start + 10000)
  assert.match(view(310).main.hint, /5 分钟/)
  streams.r.steps.push({ action: '收到工具结果', at: date(311) })
  assert.equal(view(311).tone, 'run')
  assert.deepEqual(view(311).rows.map(r => r.id), ['d', 'm'])
})

test('等待启动、授权、点名上限、验收和出错分别呈现，断线优先于计时', () => {
  const { state, view, data } = setup()
  state.runs[0].status = 'queued'
  assert.equal(view(600).caption, '等待启动')
  state.runs[0].status = 'held'
  state.cards = [{ id: 'card', chatId: 'g', botId: 'm', kind: 'limit', rootId: 'u', at: date(5) }]
  assert.equal(view(600).caption, '等待放行')
  assert.equal(view(600).rows.length, 1)
  state.runs[0].status = 'running'
  state.cards = [{ id: 'p', chatId: 'g', botId: 'd', kind: 'permission', runId: 'r', at: date(15), seq: 7 }]
  assert.equal(view(600).caption, '等待授权')
  assert.equal(view(600).main.card.seq, 7)
  data.online = false
  assert.equal(view(600).caption, '连接中断')
  data.online = true
  state.runs = []
  state.cards[0].kind = 'review'
  assert.equal(view(600).caption, '等待验收')
  state.cards[0].kind = 'timeout'
  assert.equal(view(600).caption, '执行中断')
  state.cards[0].kind = 'idea'
  assert.equal(view(600).show, false)
})

test('并行工作按人计数，单个成员长时间无输出也能看到', () => {
  const { state, view } = setup()
  state.tasks = [{ id: 't', chatId: 'g', creator: 'm', title: '写代码', created: date(0) }]
  state.runs[0].taskId = 't'
  state.runs.push({ ...run, id: 'other', botId: 'a', started: date(100) },
    { ...run, id: 'next', status: 'queued', started: null })
  assert.equal(view(110).caption, '2 人执行中 · 1 人跟进')
  assert.equal(view(130).tone, 'quiet')
  assert.equal(view(130).main.id, 'd')
  assert.equal(view(130).rows.length, 3)
})

test('关闭过程时仍能判断是否停滞，不展示工具细节', () => {
  const { display, view } = setup()
  display.process = false
  assert.equal(view(12).main.tone, 'run')
  assert.equal(view(130).tone, 'quiet')
  assert.doesNotMatch(JSON.stringify(view(130)), /命令/)
})

test('明确区分停止与完成，完成摘要短暂保留，清除后不会复现', () => {
  const { state, view } = setup()
  state.runs = []
  state.recent = [{ ...run, status: 'stopped', ended: date(40) }]
  assert.equal(view(41).caption, '已停止')
  state.recent[0].status = 'done'
  assert.equal(view(41).caption, '本轮结束')
  assert.equal(view(45).show, true)
  assert.equal(view(46).show, false)
  assert.equal(view(160).rows.length, 0)
  state.recent = []
  assert.equal(view(41).show, false)
})
