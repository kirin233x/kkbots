// 各种弹窗。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act, bot, chat, name, select, toast } from './store.js'
import { Modal, Avatar, confirm, useForm } from './ui.js'

const close = () => set({ modal: null })

const colors = ['#8b7cf6', '#3fb68b', '#f0a04b', '#4c9bf5', '#e5677a', '#d96cc7', '#35b8c4', '#9aa35a']
const faces = ['', '🧭', '🛠️', '📎', '🔍', '🧪', '📝', '🎨', '📊', '🦊', '🐙', '🦉']

const templates = [
  { key: '空白', intro: '', soul: '' },
  { key: '评审', intro: '挑毛病，只看不改', soul: '# 评审\n\n挑毛病，只看不改。\n\n## 我怎么做事\n\n- 先读改动和相关代码，再下结论。\n- 按严重程度排：会出错的、有风险的、可以更好的。\n- 每条给出位置和理由。\n\n## 绝不\n\n- 不自己改代码。\n- 不为了凑数提无关紧要的意见。\n' },
  { key: '测试', intro: '写测试、复现问题', soul: '# 测试\n\n写测试、复现问题。\n\n## 我怎么做事\n\n- 先找到能稳定复现的步骤。\n- 测试结果如实报告，没跑过就说没跑过。\n\n## 绝不\n\n- 不为了让测试通过而改弱断言。\n' },
  { key: '产品', intro: '梳理需求、写验收标准', soul: '# 产品\n\n梳理需求、写验收标准。\n\n## 我怎么做事\n\n- 先问清谁用、解决什么问题。\n- 产出短的需求说明和可检查的验收标准。\n\n## 绝不\n\n- 不替用户做取舍，列出选项让用户定。\n' },
]

function BotEditor({ id, tab: first }) {
  const existing = id && bot(id)
  const { form, setForm, bind, busy, setBusy } = useForm(existing
    ? { ...existing }
    : { name: '', avatar: '', color: colors[Math.floor(Math.random() * colors.length)], intro: '', backend: store.state.backends.includes('claude') ? 'claude' : store.state.backends[0], model: '', workdir: store.state.bots[0]?.workdir || '' })
  const [tab, setTab] = useState(first || 'profile')
  const [template, setTemplate] = useState('空白')
  const [files, setFiles] = useState(null)
  const [texts, setTexts] = useState({})

  useEffect(() => {
    if (id) act('botFiles', { id }).then(f => f && setFiles(f))
  }, [id])

  const fileValue = key => texts[key] ?? files?.[key] ?? ''

  const save = async () => {
    setBusy(true)
    const input = { name: form.name, avatar: form.avatar, color: form.color, intro: form.intro, backend: form.backend, model: form.model.trim(), workdir: form.workdir }
    if (tab === 'soul' || tab === 'memory') {
      const ok = await act('saveBotFile', { id, file: tab === 'soul' ? 'SOUL.md' : 'MEMORY.md', text: fileValue(tab) })
      if (ok) { toast('已保存', 'ok'); close() }
    } else if (existing) {
      if (await act('updateBot', { id, bot: input })) close()
    } else {
      const out = await act('createBot', { bot: input, soul: templates.find(t => t.key === template).soul.replace(/^# .*/, '# ' + form.name.trim()) })
      if (out) { close(); select('dm-' + out.id) }
    }
    setBusy(false)
  }

  const remove = async () => {
    if (!await confirm('删除 bot', `删除「${existing.name}」？私聊记录和它没做完的任务会删掉，它的文件夹挪到回收目录。`, '删除', true)) return
    if (await act('deleteBot', { id })) close()
  }

  const pick = async () => {
    const out = await act('pickDirectory')
    if (out?.path) setForm(f => ({ ...f, workdir: out.path }))
  }

  const profile = html`
    ${!existing && html`<div class="field"><label>从模板开始</label><div class="chips">
      ${templates.map(t => html`<button type="button" class=${template === t.key ? 'on' : ''} onClick=${() => {
        setTemplate(t.key)
        setForm(f => ({ ...f, intro: t.intro, name: f.name || (t.key === '空白' ? '' : t.key) }))
      }}>${t.key}</button>`)}
    </div></div>`}
    <div class="identity">
      <${Avatar} info=${form} size=${64}/>
      <div class="grow">
        <div class="field"><label for="f-name">名字</label><input id="f-name" autofocus=${!existing} maxlength="20" placeholder="群里用 @名字 叫它" ...${bind('name')}/></div>
        <div class="field"><label for="f-intro">一句话简介</label><input id="f-intro" placeholder="主 bot 按这句话决定派什么活给它" ...${bind('intro')}/></div>
      </div>
    </div>
    <div class="field"><label>样子</label>
      <div class="swatches">${colors.map(c => html`<button type="button" aria-label=${'颜色 ' + c} class=${form.color === c ? 'on' : ''} style=${`background:${c}`} onClick=${() => setForm(f => ({ ...f, color: c }))}></button>`)}</div>
      <div class="faces">${faces.map(a => html`<button type="button" class=${form.avatar === a ? 'on' : ''} onClick=${() => setForm(f => ({ ...f, avatar: a }))}>${a || html`<${Avatar} info=${{ ...form, avatar: '' }} size=${24}/>`}</button>`)}</div>
    </div>
    <div class="columns">
      <div class="field"><label for="f-backend">后端</label><select id="f-backend" value=${form.backend} onChange=${bind('backend').onInput}>
        ${store.state.backends.map(b => html`<option value=${b} selected=${b === form.backend}>${{ claude: 'Claude Code', dsh: 'DeepSeek Harness (dsh)' }[b] || b}</option>`)}
      </select></div>
      <div class="field"><label for="f-model">模型</label><input id="f-model" placeholder="留空用后端默认" ...${bind('model')}/></div>
    </div>
    <div class="field"><label for="f-dir">工作目录</label>
      <div class="line"><input id="f-dir" class="grow" placeholder="留空用默认目录" ...${bind('workdir')}/>${store.host && html`<button type="button" onClick=${pick}>选择…</button>`}</div>
      <p class="muted small">它在这里读写文件。共用同一个目录的任务会排队。</p>
    </div>`

  const editor = (key, hint) => files === null ? html`<p class="muted">读取中…</p>` : html`
    <p class="muted small">${hint}</p>
    <textarea class="file" key=${key} autofocus value=${fileValue(key)} onInput=${e => setTexts(t => ({ ...t, [key]: e.target.value }))} spellcheck="false"></textarea>`

  const body = tab === 'soul' ? editor('soul', 'SOUL.md：它是谁、怎么做事、绝不做什么。每次开工都会带上。')
    : tab === 'memory' ? editor('memory', 'MEMORY.md：只有它自己能看到。它会自己记，你也可以改。')
    : tab === 'skills' ? html`
      <p class="muted small">在 <code>${files?.dir}/skills/名字/SKILL.md</code> 写一份做事方法，它就会在用得上时读。也可以直接让它「把刚才的做法存成技能」。</p>
      ${files?.skills?.length ? html`<ul class="skills">${files.skills.map(s => html`<li><b>${s.name}</b><span class="muted">${s.summary}</span></li>`)}</ul>` : html`<p class="muted">还没有技能。</p>`}
      ${store.host && html`<button onClick=${() => act('reveal', { id })}>打开文件夹</button>`}`
    : profile

  return html`<${Modal} title=${existing ? existing.name : '新建 bot'} onClose=${close} wide=${true} footer=${html`
      ${existing && html`<button class="ghost danger-text" onClick=${remove}>删除</button>`}
      <span class="spacer"></span>
      <button onClick=${close}>取消</button>
      ${tab !== 'skills' && html`<button class="primary" disabled=${busy || !form.name.trim()} onClick=${save}>${existing ? '保存' : '创建'}</button>`}`}>
    ${existing && html`<div class="tabs">${[['profile', '资料'], ['soul', '人格'], ['memory', '记忆'], ['skills', '技能']].map(([k, label]) =>
      html`<button class=${tab === k ? 'on' : ''} onClick=${() => setTab(k)}>${label}</button>`)}</div>`}
    ${body}
  </${Modal}>`
}

function GroupEditor({ id }) {
  const existing = id && chat(id)
  const [title, setTitle] = useState(existing?.name || '')
  const [members, setMembers] = useState(existing?.members || [])
  const [leader, setLeader] = useState(existing?.leader || '')
  const lead = members.includes(leader) ? leader : members[0]
  const toggle = m => setMembers(ms => ms.includes(m) ? ms.filter(x => x !== m) : [...ms, m])
  const save = async () => {
    const out = await act('saveGroup', { id: id || '', name: title, members, leader: lead })
    if (out) { close(); if (!id) select(out.id) }
  }
  return html`<${Modal} title=${existing ? '编辑群聊' : '新建群聊'} onClose=${close} footer=${html`
      <button onClick=${close}>取消</button>
      <button class="primary" disabled=${!title.trim() || !members.length} onClick=${save}>${existing ? '保存' : '创建'}</button>`}>
    <div class="field"><label for="g-name">群名</label><input id="g-name" autofocus value=${title} onInput=${e => setTitle(e.target.value)}/></div>
    <div class="field"><label>成员</label>
      <div class="checks">${store.state.bots.map(b => html`<label key=${b.id} class=${members.includes(b.id) ? 'on' : ''}>
        <input type="checkbox" checked=${members.includes(b.id)} onChange=${() => toggle(b.id)}/>
        <${Avatar} id=${b.id} size=${28}/><span><b>${b.name}</b><span class="muted small">${b.intro}</span></span>
      </label>`)}</div>
    </div>
    <div class="field"><label for="g-leader">主 bot</label>
      <select id="g-leader" value=${lead} onChange=${e => setLeader(e.target.value)} disabled=${!members.length}>
        ${members.map(m => html`<option value=${m} selected=${m === lead}>${name(m)}</option>`)}
      </select>
      <p class="muted small">没有 @ 谁的消息由它回答，大一点的事由它拆开派出去。</p>
    </div>
  </${Modal}>`
}

function Settings() {
  const { form, setForm, busy, setBusy } = useForm({ ...store.state.settings })
  const num = key => ({ type: 'number', value: form[key], onInput: e => setForm(f => ({ ...f, [key]: e.target.value })) })
  const text = key => ({ value: form[key], onInput: e => setForm(f => ({ ...f, [key]: e.target.value })) })
  const save = async () => {
    setBusy(true)
    const settings = { ...form, chainLimit: +form.chainLimit, concurrency: +form.concurrency, timeoutMinutes: +form.timeoutMinutes }
    if (await act('saveSettings', { settings })) close()
    setBusy(false)
  }
  const mode = (value, title, hint) => html`<label class=${'radio' + (form.permissionMode === value ? ' on' : '')}>
    <input type="radio" name="mode" checked=${form.permissionMode === value} onChange=${() => setForm(f => ({ ...f, permissionMode: value }))}/>
    <span><b>${title}</b><span class="muted small">${hint}</span></span></label>`
  return html`<${Modal} title="设置" onClose=${close} wide=${true} footer=${html`
      <button onClick=${close}>取消</button><button class="primary" disabled=${busy} onClick=${save}>保存</button>`}>
    <div class="columns">
      <div class="field"><label>怎么称呼你</label><input ...${text('userName')}/></div>
      <div class="field"><label>外观</label><select value=${form.theme} onChange=${e => setForm(f => ({ ...f, theme: e.target.value }))}>
        ${[['system', '跟随系统'], ['dark', '深色'], ['light', '浅色']].map(([v, l]) => html`<option value=${v} selected=${v === form.theme}>${l}</option>`)}
      </select></div>
    </div>
    <div class="field"><label>权限</label>
      ${mode('auto', '自动判断', '由后端判断哪些操作可以直接做，拿不准的会问你。需要账号支持。')}
      ${mode('all', '完全放行', '都直接做。删工作目录以外的文件、推送代码、用 sudo、把密钥发出去，这几类仍然要你点头。')}
    </div>
    <div class="columns three">
      <div class="field"><label>互相点名上限</label><input min="1" max="100" ...${num('chainLimit')}/></div>
      <div class="field"><label>同时进行的任务</label><input min="1" max="10" ...${num('concurrency')}/></div>
      <div class="field"><label>单个任务时限（分钟）</label><input min="1" ...${num('timeoutMinutes')}/></div>
    </div>
    <label class="switch"><input type="checkbox" checked=${form.notify} onChange=${e => setForm(f => ({ ...f, notify: e.target.checked }))}/>
      <span>系统通知：需要你决定、做完了、出错了时提醒</span></label>
    <div class="field"><label>Claude Code 路径</label><input placeholder="留空自动查找" ...${text('claudePath')}/></div>
    <div class="field"><label>dsh 路径</label><input placeholder="留空自动查找" ...${text('dshPath')}/></div>
    <p class="muted small">数据保存在 <code>${store.state.dataDir}</code>${store.host ? html`　<button class="link" onClick=${() => act('reveal', {})}>打开</button>` : ''}<br/>
    网关地址和密钥从环境变量读取，应用不保存。</p>
  </${Modal}>`
}

function Common() {
  const [text, setText] = useState(null)
  useEffect(() => { act('common').then(o => o && setText(o.text)) }, [])
  const save = async () => { if (await act('saveCommon', { text })) { toast('已保存', 'ok'); close() } }
  return html`<${Modal} title="通识" onClose=${close} wide=${true} footer=${html`
      <button onClick=${close}>取消</button><button class="primary" disabled=${text === null} onClick=${save}>保存</button>`}>
    <p class="muted small">所有成员每次开工都会带上。bot 只能提议，要你点头才写进来。</p>
    <textarea class="file" autofocus placeholder="例如：\n- 项目在 ~/code/app\n- 提交信息用中文" value=${text ?? ''} disabled=${text === null} onInput=${e => setText(e.target.value)}></textarea>
  </${Modal}>`
}

// Log 打开时才去读完整日志。
function Log({ runId, live }) {
  const [lines, setLines] = useState(null)
  const box = useRef()
  const running = store.state.runs.some(r => r.id === runId && r.status === 'running')
  useEffect(() => {
    let timer, gone = false
    const read = async () => {
      const out = await act('logs', { id: runId })
      if (gone) return
      setLines(Array.isArray(out) ? out : [])
      if (running) timer = setTimeout(read, 1500)
    }
    read()
    return () => { gone = true; clearTimeout(timer) }
  }, [runId, running])
  useEffect(() => { if (live && box.current) box.current.scrollTop = box.current.scrollHeight }, [lines])
  return html`<${Modal} title="执行过程" onClose=${close} wide=${true}>
    <div class="log" ref=${box}>
      ${lines === null ? html`<p class="muted">读取中…</p>` : !lines.length ? html`<p class="muted">没有记录。</p>` : lines.map(l => html`<pre>${l}</pre>`)}
    </div>
  </${Modal}>`
}

function Switcher() {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const items = store.state.chats.filter(c => c.name.toLowerCase().includes(query.trim().toLowerCase()))
  const go = c => { close(); if (c) select(c.id) }
  const key = e => {
    if (e.isComposing || e.keyCode === 229) return
    if (e.key === 'ArrowDown') { e.preventDefault(); setIndex(i => Math.min(i + 1, items.length - 1)) }
    if (e.key === 'ArrowUp') { e.preventDefault(); setIndex(i => Math.max(i - 1, 0)) }
    if (e.key === 'Enter') { e.preventDefault(); go(items[index]) }
  }
  return html`<${Modal} title="查找会话" onClose=${close}>
    <input autofocus placeholder="输入名字" value=${query} onInput=${e => { setQuery(e.target.value); setIndex(0) }} onKeyDown=${key}/>
    <div class="switch-list">
      ${items.map((c, i) => html`<button class=${i === index ? 'current' : ''} onMouseEnter=${() => setIndex(i)} onClick=${() => go(c)}>
        ${c.kind === 'dm' ? html`<${Avatar} id=${c.members[0]} size=${28}/>` : html`<span class="avatar all" style="--s:28px">群</span>`}
        <b>${c.name}</b><span class="muted small">${c.kind === 'dm' ? '私聊' : '群聊'}</span></button>`)}
      ${!items.length && html`<p class="muted">没有匹配的会话。</p>`}
    </div>
  </${Modal}>`
}

export function Dialogs() {
  const m = store.modal
  if (!m) return null
  switch (m.type) {
    case 'bot': return html`<${BotEditor} key=${m.id + m.tab} id=${m.id} tab=${m.tab}/>`
    case 'group': return html`<${GroupEditor} key=${m.id} id=${m.id}/>`
    case 'settings': return html`<${Settings}/>`
    case 'common': return html`<${Common}/>`
    case 'log': return html`<${Log} key=${m.runId} runId=${m.runId} live=${m.live}/>`
    case 'switcher': return html`<${Switcher}/>`
  }
  return null
}
