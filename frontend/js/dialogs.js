// 各种弹窗。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act, bot, chat, chatName, name, topicsOf, ordered, select, toast, jump } from './store.js'
import { Icon, Modal, Segments, Stepper, Toggle, confirm, time, useForm } from './ui.js'
import { Avatar, Cluster } from './shape.js'
import { openMenu } from './menu.js'
import { Accounts } from './accounts.js'
import { Glide, Presence } from './motion.js'
import { Looks } from './create.js'
import { Brain, Folder } from './brain.js'
import { Changes } from './changes.js'
import { Picture } from './files.js'
import { Peek, Works } from './works.js'
import { PhoneSettings } from './phone.js'
import { Phones } from './phones.js'
import { RoutineEditor } from './routines.js'
import { Skills } from './skills.js'
import { Upkeep } from './memory.js'

const close = () => set({ modal: null })

function BotEditor({ id, tab: first }) {
  const existing = bot(id)
  const { form, setForm, bind, busy, setBusy } = useForm({ ...existing })
  const [tab, setTab] = useState(first || 'profile')
  const [files, setFiles] = useState(null)
  const [texts, setTexts] = useState({})
  const reload = () => act('botFiles', { id }).then(f => f && setFiles(f))
  useEffect(() => { reload() }, [id])
  const fileValue = key => texts[key] ?? files?.[key] ?? ''

  const save = async () => {
    setBusy(true)
    const { name, avatar, color, intro, backend, model, effort, workdir } = form
    let ok = await act('updateBot', { id, bot: { name, avatar, color, intro, backend, model, effort, workdir } })
    for (const [key, file] of [['soul', 'SOUL.md'], ['memory', 'MEMORY.md']]) {
      if (ok && texts[key] !== undefined) ok = await act('saveBotFile', { id, file, text: texts[key] })
    }
    setBusy(false)
    if (ok) { toast('已保存', 'ok'); close() }
  }
  const send = async memory => {
    const out = await act('exportBot', { id, yes: memory })
    if (!out || out.path === '') return
    if (out.data) {
      const a = document.createElement('a')
      a.href = URL.createObjectURL(new Blob([Uint8Array.from(atob(out.data), c => c.charCodeAt(0))], { type: 'application/zip' }))
      a.download = out.name
      a.click()
      setTimeout(() => URL.revokeObjectURL(a.href), 10000)
    }
    toast('导出好了' + (out.dropped ? `，去掉了 ${out.dropped} 行像密钥的` : ''), 'ok')
  }
  const remove = async () => {
    if (!await confirm('删除 bot', `删除「${existing.name}」？私聊记录和它没做完的任务会删掉，它的文件夹挪到回收目录。`, '删除', true)) return
    if (await act('deleteBot', { id })) close()
  }

  const editor = (key, hint, extra) => html`<div key=${key} class="tab-page"><p class="muted">${hint}</p>${extra}
    <textarea class="file" disabled=${files === null} value=${files === null ? '' : fileValue(key)} onInput=${e => { const v = e.target.value; setTexts(t => ({ ...t, [key]: v })) }} spellcheck="false" aria-label=${key}></textarea></div>`
  const body = tab === 'soul' ? editor('soul', '它是谁、怎么做事、绝不做什么。每次开工都会带上。')
    : tab === 'memory' ? editor('memory', '只有它自己能看到。它会自己记，你也可以改。', html`<${Upkeep} id=${id} files=${files} dirty=${texts.memory !== undefined && texts.memory !== files?.memory} reload=${() => { setTexts(({ memory, ...rest }) => rest); reload() }}/>`)
    : tab === 'skills' ? html`<div key="skills" class="tab-page"><${Skills} owner=${id}/></div>`
    : html`<div key="profile" class="tab-page">
      <div class="portrait"><${Avatar} info=${form} size=${92} live=${true} watch=${true}/>
        <input class="name" maxlength="20" aria-label="名字" autocomplete="off" spellcheck="false" ...${bind('name')}/>
        <input class="intro" placeholder="一句话说清它擅长什么" aria-label="一句话简介" autocomplete="off" ...${bind('intro')}/></div>
      <${Looks} form=${form} setForm=${setForm}/>
      <div class="rows"><${Brain} form=${form} setForm=${setForm}/><${Folder} form=${form} setForm=${setForm} bind=${bind}/></div>
    </div>`

  const tabs = html`<${Segments} label="栏目" value=${tab} onChange=${setTab} options=${[['profile', '资料'], ['soul', '人格'], ['memory', '记忆'], ['skills', '技能']]}/>`
  return html`<${Modal} title=${existing.name} head=${tabs} onClose=${close} size="wide" footer=${html`
      <button class="quiet danger-text" onClick=${remove}>删除</button>
      <button class="quiet" aria-haspopup="menu" onClick=${e => openMenu(e, [{ text: '人格、技能和定时', run: () => send(false) }, { text: '连记忆一起', run: () => send(true) }])}>导出</button><span class="spacer"></span>
      <button onClick=${close}>取消</button><button class="primary" disabled=${busy || !form.name.trim()} onClick=${save}>保存</button>`}>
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
  const ready = title.trim() && members.length
  const save = async e => {
    e?.preventDefault()
    if (!ready) return
    const out = await act('saveGroup', { id: id || '', name: title, members, leader: lead })
    if (out) { close(); if (!id) select(out.id) }
  }
  return html`<${Modal} title=${existing ? '编辑群聊' : '新建群聊'} onClose=${close} size="wide" footer=${html`<span class="spacer"></span>
      <button onClick=${close}>取消</button><button class="primary" disabled=${!ready} onClick=${save}>${existing ? '保存' : '创建'}</button>`}>
    <form onSubmit=${save}><input class="name" autofocus maxlength="30" placeholder="群叫什么？" aria-label="群名" autocomplete="off" value=${title} onInput=${e => setTitle(e.target.value)}/></form>
    <div class="crew">${store.state.bots.map(b => {
      const on = members.includes(b.id)
      return html`<button key=${b.id} aria-pressed=${on} title=${b.intro} onClick=${() => toggle(b.id)}>
        <${Avatar} id=${b.id} size=${56} mood=${on ? 'idle' : 'sleep'} live=${on}/><span>${b.name}</span></button>`
    })}</div>
    <div class="rows"><div class="set"><span>谁牵头</span>${members.length ? html`<${Segments} label="谁牵头" value=${lead} onChange=${setLeader} options=${members.map(m => [m, bot(m)?.name])}/>` : html`<span class="muted">先点上面，把成员叫进来</span>`}</div></div>
    <p class="muted">没有 @ 谁的消息由牵头的回答，大一点的事由它拆开派出去。</p>
  </${Modal}>`
}

// 设置改了就存，没有保存按钮。
function Settings({ page: first }) {
  const s = store.state.settings
  const put = patch => act('saveSettings', { settings: { ...store.state.settings, ...patch } })
  const line = key => ({ defaultValue: s[key], onBlur: e => e.target.value !== s[key] && put({ [key]: e.target.value }), onKeyDown: e => e.key === 'Enter' && e.target.blur() })
  const pages = [['通用', 'gear'], ['聊天', 'group'], ['任务与权限', 'tasks'], ['额度与账号', 'meter'], store.phones && ['手机', 'phone'], ['后端与数据', 'inbox']].filter(Boolean)
  const [page, selectPage] = useState(first || '通用')
  return html`<${Modal} title="设置" onClose=${close} size="preferences" bare>
    <nav aria-label="设置分类">
      <h2>设置</h2>
      ${pages.map(([label, icon]) => html`<button key=${label} aria-current=${page === label ? 'page' : undefined}
        onClick=${() => selectPage(label)}><${Icon} name=${icon} size=${18}/>${label}</button>`)}
    </nav>
    <section>
      <header><h2>${page}</h2><button class="tool" onClick=${close} aria-label="关闭"><${Icon} name="close"/></button></header>
      <div class="preferences-page" key=${page}>
        ${page === '通用' && html`<div class="rows">
          <label class="set"><span>怎么称呼你</span><input class="bare" ...${line('userName')}/></label>
          <div class="set"><span>外观</span><${Segments} label="外观" value=${s.theme || 'system'} onChange=${theme => put({ theme })} options=${[['system', '跟随系统'], ['light', '浅色'], ['dark', '深色']]}/></div>
          <div class="set"><span>系统通知<small>要你决定、做完了、出错了</small></span><${Toggle} label="系统通知" on=${s.notify} onChange=${notify => put({ notify })}/></div>
        </div>`}
        ${page === '聊天' && html`<div class="rows">
          <h3 class="display-title">展示</h3>
          ${[['time','展示时间'], ['copy','展示复制按钮'], ['process','展示思考过程']].map(([key,label]) => html`<div class="set" key=${key}>
            <span>${label}</span><${Toggle} label=${label} on=${store.display[key]} onChange=${v => set({ display: { ...store.display, [key]: v } })}/>
          </div>`)}
        </div>`}
        ${page === '任务与权限' && html`<div class="rows">
          <div class="set"><span>放手程度<small>${s.permissionMode === 'auto' ? '后端判断能不能直接做，拿不准的问你' : '都直接做；删外部文件、推送、sudo、外发密钥仍要你点头'}</small></span><${Segments} label="放手程度" value=${s.permissionMode} onChange=${permissionMode => put({ permissionMode })} options=${[['auto', '自动判断'], ['all', '直接做']]}/></div>
          <div class="set"><span>代码任务用独立副本<small>${s.noCopy ? '直接改你的目录，同一个目录的任务要排队' : '通过后才合进你的目录，几个任务能同时做'}</small></span><${Toggle} label="代码任务用独立副本" on=${!s.noCopy} onChange=${on => put({ noCopy: !on })}/></div>
          <div class="set"><span>每件都等我点头<small>${s.careful ? '改动、定时都等你同意，出错也先问你' : '现在是直接做完告诉你，每件都能退回，搞不定才找你'}</small></span><${Toggle} label="每件都等我点头" on=${s.careful} onChange=${careful => put({ careful })}/></div>
          <div class="set"><span>每晚整理记忆<small>夜里闲下来时，每个 bot 用自己的模型整理一遍，会花一点额度</small></span><${Toggle} label="每晚整理记忆" on=${!s.noUpkeep} onChange=${on => put({ noUpkeep: !on })}/></div>
          ${store.state.allows?.length > 0 && html`<div class="set allows"><span>总是允许的<small>收回以后又会问你</small></span><div>${store.state.allows.map(a => html`<p key=${a.id}><span title=${a.dir}>在 ${a.dir.split(/[\\/]/).pop()} 里${a.text}</span><button class="quiet" onClick=${() => act('removeAllow', { id: a.id })}>收回</button></p>`)}</div></div>`}
          <div class="set"><span>互相点名上限<small>到了就停下来问你</small></span><${Stepper} label="互相点名上限" value=${s.chainLimit} max=${100} onChange=${chainLimit => put({ chainLimit })}/></div>
          <div class="set"><span>同时进行的任务</span><${Stepper} label="同时进行的任务" value=${s.concurrency} max=${10} onChange=${concurrency => put({ concurrency })}/></div>
          <div class="set"><span>单个任务时限<small>分钟</small></span><${Stepper} label="单个任务时限" value=${s.timeoutMinutes} max=${600} step=${5} onChange=${timeoutMinutes => put({ timeoutMinutes })}/></div>
        </div>`}
        ${page === '额度与账号' && html`<${Accounts}/>`}
        ${page === '手机' && html`<${Phones}/>`}
        ${page === '后端与数据' && html`<div class="rows">
          ${store.state.backends.map(b => html`<label class="set" key=${b.id}><span>${b.name}<small>${b.found ? '已找到' : '本机没找到'}</small></span><input class="bare" placeholder="自动查找" aria-label=${b.name + ' 路径'} defaultValue=${s.paths?.[b.id] || ''}
            onBlur=${e => { const v = e.target.value.trim(); if (v !== (s.paths?.[b.id] || '')) { delete store.catalogs[b.id]; put({ paths: { ...s.paths, [b.id]: v } }) } }} onKeyDown=${e => e.key === 'Enter' && e.target.blur()}/></label>`)}
        </div>
        <p class="faint">数据在 <span class="path">${store.state.dataDir}</span>${store.host ? html`　<button class="link" onClick=${() => act('reveal', {})}>打开</button>` : ''}<br/>网关地址和密钥从环境变量读取，应用不保存。</p>`}
      </div>
    </section>
  </${Modal}>`
}

function Common() {
  const [text, setText] = useState(null)
  useEffect(() => { act('common').then(o => o && setText(o.text)) }, [])
  const [tab, setTab] = useState('text')
  const save = async () => { if (await act('saveCommon', { text })) { toast('已保存', 'ok'); close() } }
  const head = html`<${Segments} label="栏目" value=${tab} onChange=${setTab} options=${[['text', '通识'], ['skills', '共享技能']]}/>`
  if (tab === 'skills') return html`<${Modal} title="共享技能" head=${head} onClose=${close} size="wide"><div key="skills" class="tab-page"><${Skills}/></div></${Modal}>`
  return html`<${Modal} title="通识" head=${head} onClose=${close} size="wide" footer=${html`<span class="spacer"></span>
      <button onClick=${close}>取消</button><button class="primary" disabled=${text === null} onClick=${save}>保存</button>`}>
    <p class="muted">所有成员每次开工都会带上。bot 只能提议，要你点头才写进来。</p>
    <textarea class="file" autofocus placeholder="例如：\n- 项目在 ~/code/app\n- 提交信息用中文" value=${text ?? ''} disabled=${text === null} aria-label="通识" onInput=${e => setText(e.target.value)}></textarea>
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
  const follow = useRef(true)
  useEffect(() => {
    if (live && follow.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines, live])
  const steps = []
  for (const line of lines || []) {
    const result = line.startsWith('结果 ')
    if (result && steps.at(-1)?.tool && !steps.at(-1).output) {
      steps.at(-1).output = line.slice(3)
      continue
    }
    const prompt = line.startsWith('提示词\n')
    const error = /^(出错|用户拒绝)/.test(line) || line.includes('（已拒绝')
    const command = line.startsWith('运行命令 ')
    const title = prompt ? '对话上下文' : error ? '异常或拒绝' : result ? '工具输出' : command ? '执行命令' : line.split('\n')[0].slice(0, 50)
    steps.push({ title, error, tool: !prompt && !result && !error, body: prompt ? line.slice(4) : command ? line.slice(5) : line })
  }
  return html`<${Modal} title="执行过程" onClose=${close} size="wide">
    <div class="log-summary">${running ? '进行中' : '已结束'} · ${steps.length} 条记录</div>
    <div class="log" ref=${box} onScroll=${e => {
      const el = e.currentTarget
      follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 32
    }}>
      ${lines === null ? '加载中…' : !lines.length ? (running ? '等待第一步…' : '没有记录。') : steps.map((step,i) => html`<details key=${i} class=${step.error ? 'problem' : ''}>
        <summary><b>${i+1}</b>${step.title}${step.title === '执行命令' && html`<code>${step.body.split('\n')[0]}</code>`}</summary>
        <pre>${step.body}</pre>
        ${step.output && html`<strong>输出</strong><pre>${step.output}</pre>`}
      </details>`)}
    </div>
  </${Modal}>`
}

function Switcher() {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const [hits, setHits] = useState([])
  const q = query.trim().toLowerCase()
  // 停下来一会儿再搜。一个字太宽，除非是汉字。
  useEffect(() => {
    if (q.length < 2 && !/[\u3400-\u9fff]/.test(q)) return setHits([])
    let gone = false
    const timer = setTimeout(async () => {
      const out = await act('search', { text: q })
      if (!gone && Array.isArray(out)) setHits(out.filter(h => chat(h.chatId)))
    }, 140)
    return () => { gone = true; clearTimeout(timer) }
  }, [q])
  const commands = [
    { key: 'new-bot', name: '新建 bot', icon: 'plus', run: () => set({ modal: null, create: {} }) },
    { key: 'new-group', name: '新建群聊', icon: 'group', run: () => set({ modal: { type: 'group' } }) },
    { key: 'theme', name: '切换深浅色', icon: 'moon', run: () => { close(); act('saveSettings', { settings: { ...store.state.settings, theme: getComputedStyle(document.documentElement).colorScheme === 'dark' ? 'light' : 'dark' } }) } },
    { key: 'common', name: '通识', icon: 'book', run: () => set({ modal: { type: 'common' } }) },
    { key: 'settings', name: '设置', icon: 'gear', run: () => set({ modal: { type: 'settings' } }) },
  ]
  const items = [...ordered().flatMap(c => [c, ...topicsOf(c.id)]).map(c => ({ key: c.id, name: chatName(c), chat: c, run: () => { close(); select(c.id) } })), ...commands].filter(x => x.name.toLowerCase().includes(q))
  const first = items.length
  for (const h of hits) items.push({ key: h.id, hit: h, name: h.text, run: () => { close(); jump(h) } })
  const words = q.split(/\s+/).filter(Boolean).map(w => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const glow = text => words.length ? text.split(new RegExp(`(${words.join('|')})`, 'gi')).map((s, i) => i % 2 ? html`<mark>${s}</mark>` : s) : text
  const key = e => {
    if (e.isComposing || e.keyCode === 229) return
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step && items.length) { e.preventDefault(); setIndex(i => (i + step + items.length) % items.length) }
    if (e.key === 'Enter') { e.preventDefault(); items[index]?.run() }
  }
  const list = useRef()
  useEffect(() => { list.current?.querySelector('[data-on="true"]')?.scrollIntoView({ block: 'nearest' }) }, [index])
  return html`<${Modal} title="查找" onClose=${close} size="palette" bare=${true}>
    <input class="find" autofocus placeholder="找会话、聊天记录，或者做点什么" aria-label="查找" value=${query} onInput=${e => { setQuery(e.target.value); setIndex(0) }} onKeyDown=${key}/>
    <div class="found" ref=${list}><${Glide}/>
      ${items.map((x, i) => x.hit ? html`${i === first && html`<h4 key="hits">聊天记录</h4>`}<button key=${x.key} class="hit" data-on=${i === index} onMouseMove=${() => index !== i && setIndex(i)} onClick=${x.run}>
        <span class="hit-text">${glow(x.name)}</span><small>${name(x.hit.sender)} · ${chatName(chat(x.hit.chatId))} · ${time(x.hit.created)}</small></button>` : html`<button key=${x.key} data-on=${i === index} onMouseMove=${() => index !== i && setIndex(i)} onClick=${x.run}>
        ${x.chat ? x.chat.kind === 'dm' ? html`<${Avatar} id=${x.chat.members[0]} size=${24}/>` : html`<${Cluster} ids=${x.chat.members} size=${24}/>` : html`<span class="glyph"><${Icon} name=${x.icon} size=${17}/></span>`}
        <span>${x.name}</span></button>`)}
      ${!items.length && html`<p class="blank">没有找到。</p>`}
    </div>
  </${Modal}>`
}

function dialog(m) {
  switch (m?.type) {
    case 'bot': return bot(m.id) && html`<${BotEditor} key=${'bot' + m.id} id=${m.id} tab=${m.tab}/>`
    case 'group': return html`<${GroupEditor} key=${'group' + m.id} id=${m.id}/>`
    case 'settings': return html`<${Settings} key="settings" page=${m.page}/>`
    case 'common': return html`<${Common} key="common"/>`
    case 'log': return html`<${Log} key=${'log' + m.runId} runId=${m.runId} live=${m.live}/>`
    case 'changes': return html`<${Changes} key=${'changes' + m.taskId} taskId=${m.taskId} first=${m.key} close=${close}/>`
    case 'phone': return html`<${PhoneSettings} key="phone" close=${close}/>`
    case 'work': return html`<${Peek} key=${'work' + m.id} id=${m.id} back=${m.back} close=${close}/>`
    case 'works': return html`<${Works} key="works" botId=${m.botId} chatId=${m.chatId} close=${close}/>`
    case 'image': return html`<${Picture} key=${'image' + m.file.id} file=${m.file} close=${close}/>`
    case 'routine': return html`<${RoutineEditor} key=${'routine' + (m.id || '')} chatId=${m.chatId} id=${m.id} close=${close}/>`
    case 'switcher': return html`<${Switcher} key="switcher"/>`
  }
  return null
}

export const Dialogs = () => html`<${Presence}>${dialog(store.modal)}</${Presence}>`
