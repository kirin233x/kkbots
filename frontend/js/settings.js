// 设置：占满窗口，左边是分类，右边是内容。改了就存，没有保存按钮。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act } from './store.js'
import { openExternal } from './api.js'
import { Icon, Modal, Segments, Stepper, Toggle } from './ui.js'
import { Accounts, QuotaTools } from './accounts.js'
import { Phones } from './phones.js'
import { browserVoice } from './voice.js'

const close = () => set({ modal: null })

// 一行设置：左边名字和说明，右边是控件。
const Row = ({ label, note, children }) => html`<div class="set"><span>${label}${note && html`<small>${note}</small>`}</span>${children}</div>`

// 外观：三个小窗口，画的是各套主题自己的样子，所以不跟着当前主题变。
function Appearances({ value, put }) {
  const pick = (key, text) => html`<button class=${'appearance ' + key} role="radio" aria-checked=${value === key} onClick=${() => put({ theme: key })}><i><b></b><b></b></i><span>${text}</span></button>`
  return html`<div class="appearances" role="radiogroup" aria-label="外观">${pick('system', '跟随系统')}${pick('light', '浅色')}${pick('dark', '深色')}</div>`
}

// 语音输入的状态。网页版全看浏览器；桌面版问助手这台机器有没有麦克风、授没授权。
function Voice() {
  const [st, setSt] = useState(store.voiceStat)
  const desktop = store.host && store.voice
  useEffect(() => { if (desktop) act('voice').then(s => { if (s) { store.voiceStat = s; setSt(s) } }) }, [])
  let text = '正在看…', fix = ''
  if (!desktop) {
    text = store.host ? '这个版本不带语音输入' : browserVoice() ? '网页版用的是浏览器自己的语音识别' : '这个浏览器不支持语音识别，换 Safari、Chrome 或 Edge 试试'
  } else if (st) {
    if (!st.helper) text = '这个版本不带语音输入'
    else if (st.speech === 1 || st.sound === 1) {
      const speech = st.speech === 1
      text = speech ? '没有语音识别权限。到「系统设置 → 隐私与安全性 → 语音识别」里打开 kkbots' : '没有麦克风权限。到「系统设置 → 隐私与安全性 → 麦克风」里打开 kkbots'
      fix = `x-apple.systempreferences:com.apple.preference.security?Privacy_${speech ? 'SpeechRecognition' : 'Microphone'}`
    } else if (!st.mic) text = '没找到麦克风。接上耳麦或 USB 麦克风后再按一次话筒'
    else text = `可以用${st.speech === 0 || st.sound === 0 ? '，第一次按话筒时系统会问权限' : ''}${st.local ? '。只在本机识别，不联网' : '。由系统识别，可能要联网'}。现在是「${st.mic}」`
  }
  return html`<${Row} label="语音输入" note=${text}>${fix && html`<button class="quiet" onClick=${() => openExternal(fix)}>打开系统设置</button>`}</${Row}>`
}

function General() {
  const s = store.state.settings
  const put = patch => act('saveSettings', { settings: { ...store.state.settings, ...patch } })
  const name = { defaultValue: s.userName, 'aria-label': '怎么称呼你', autocomplete: 'off', onBlur: e => e.target.value !== s.userName && put({ userName: e.target.value }), onKeyDown: e => e.key === 'Enter' && e.target.blur() }
  return html`<div class="inset"><${Row} label="怎么称呼你"><input class="bare short" ...${name}/></${Row}></div>
    <h3 class="inset-title">外观</h3>
    <div class="inset"><${Appearances} value=${s.theme || 'system'} put=${put}/></div>
    <div class="inset"><${Row} label="系统通知" note="要你决定、做完了、出错了"><${Toggle} label="系统通知" on=${s.notify} onChange=${notify => put({ notify })}/></${Row}>
      <${Voice}/></div>`
}

function Chat() {
  return html`<div class="inset">${[['time', '展示时间'], ['copy', '展示复制按钮'], ['process', '展示思考过程']].map(([key, label]) => html`<${Row} key=${key} label=${label}>
      <${Toggle} label=${label} on=${store.display[key]} onChange=${v => set({ display: { ...store.display, [key]: v } })}/>
    </${Row}>`)}</div>
    <p class="inset-note">时间、复制和过程平时不显示，鼠标移到消息上才有。</p>`
}

function Tasks() {
  const s = store.state.settings
  const put = patch => act('saveSettings', { settings: { ...store.state.settings, ...patch } })
  return html`<h3 class="inset-title first">权限</h3>
    <div class="inset"><${Row} label="放手程度" note=${s.permissionMode === 'auto' ? '后端判断能不能直接做，拿不准的问你' : '都直接做；删工作目录以外的文件、推送代码、用 sudo、把密钥发出去，仍然要你点头'}>
      <${Segments} label="放手程度" value=${s.permissionMode} onChange=${permissionMode => put({ permissionMode })} options=${[['auto', '自动判断'], ['all', '直接做']]}/>
    </${Row}>
      <${Row} label="每件都等我点头" note=${s.careful ? '改动、定时都等你同意，出错也先问你' : '现在是直接做完告诉你，每件都能退回，搞不定才找你'}>
        <${Toggle} label="每件都等我点头" on=${s.careful} onChange=${careful => put({ careful })}/></${Row}>
      ${store.state.allows?.length > 0 && html`<div class="set allows"><span>总是允许的<small>收回以后又会问你</small></span><div>${store.state.allows.map(a => html`<p key=${a.id}><span title=${a.dir}>在 ${a.dir.split(/[\\/]/).pop()} 里${a.text}</span><button class="quiet" onClick=${() => act('removeAllow', { id: a.id })}>收回</button></p>`)}</div></div>`}
    </div>
    <h3 class="inset-title">任务</h3>
    <div class="inset">
      <${Row} label="代码任务用独立副本" note=${s.noCopy ? '直接改你的目录，同一个目录的任务要排队' : '通过后才合进你的目录，几个任务能同时做'}>
        <${Toggle} label="代码任务用独立副本" on=${!s.noCopy} onChange=${on => put({ noCopy: !on })}/></${Row}>
      <${Row} label="同时进行的任务" note="其余的排队"><${Stepper} label="同时进行的任务" value=${s.concurrency} max=${10} onChange=${concurrency => put({ concurrency })}/></${Row}>
      <${Row} label="单个任务时限" note="到了先暂停，问你要不要继续"><${Stepper} label="单个任务时限" value=${s.timeoutMinutes} max=${600} step=${5} onChange=${timeoutMinutes => put({ timeoutMinutes })}/></${Row}>
    </div>
    <h3 class="inset-title">协作和记忆</h3>
    <div class="inset">
      <${Row} label="互相点名上限" note="到了就停下来问你"><${Stepper} label="互相点名上限" value=${s.chainLimit} max=${100} onChange=${chainLimit => put({ chainLimit })}/></${Row}>
      <${Row} label="每晚整理记忆" note="夜里闲下来时，每个 bot 用自己的模型整理一遍，会花一点额度"><${Toggle} label="每晚整理记忆" on=${!s.noUpkeep} onChange=${on => put({ noUpkeep: !on })}/></${Row}>
    </div>`
}

function Data() {
  const s = store.state.settings
  const put = patch => act('saveSettings', { settings: { ...store.state.settings, ...patch } })
  return html`<h3 class="inset-title first">后端</h3>
    <div class="inset">${store.state.backends.map(b => html`<label class="set" key=${b.id}>
      <span>${b.name}<small class=${b.found ? 'found' : 'missing'}><i></i>${b.found ? '已找到' : '本机没找到'}</small></span>
      <input class="bare" placeholder="自动查找" aria-label=${b.name + ' 路径'} defaultValue=${s.paths?.[b.id] || ''}
        onBlur=${e => { const v = e.target.value.trim(); if (v !== (s.paths?.[b.id] || '')) { delete store.catalogs[b.id]; put({ paths: { ...s.paths, [b.id]: v } }) } }} onKeyDown=${e => e.key === 'Enter' && e.target.blur()}/>
    </label>`)}</div>
    <p class="inset-note">终端里能用，应用里就能用。启动时会从登录 shell 读环境变量（PATH、网关地址等）。</p>
    <h3 class="inset-title">数据</h3>
    <div class="inset"><${Row} label="数据目录" note=${store.state.dataDir}>${store.host ? html`<button class="quiet" onClick=${() => act('reveal', {})}>打开</button>` : ''}</${Row}></div>
    <p class="inset-note">人格、记忆、技能和聊天记录都在这个目录里。网关地址和密钥从环境变量读取，应用不保存。</p>`
}

const groups = [
  ['应用', [
    { key: '通用', icon: 'gear', blurb: '怎么称呼你、长什么样、什么时候提醒你。', body: General },
    { key: '聊天', icon: 'group', blurb: '消息里显示什么。', body: Chat },
    { key: '任务与权限', icon: 'tasks', blurb: 'bot 能自己做到哪一步，哪一步要问你。', body: Tasks },
  ]],
  ['服务', [
    { key: '额度与账号', icon: 'meter', blurb: '各家还剩多少、哪个 bot 用得多。', body: Accounts, tools: QuotaTools },
    { key: '手机', icon: 'phone', blurb: '扫码连接这台电脑，管理已绑定的手机和锁屏通知。', body: Phones, available: () => store.phones },
    { key: '后端与数据', icon: 'inbox', blurb: '用哪几个命令行，数据放在哪。', body: Data },
  ]],
]

export function Settings({ page: first }) {
  const sections = groups.map(([title, list]) => [title, list.filter(p => !p.available || p.available())])
  const pages = sections.flatMap(([, list]) => list)
  const [page, selectPage] = useState(pages.some(p => p.key === first) ? first : '通用')
  const nav = useRef()
  const now = pages.find(p => p.key === page)
  useEffect(() => { nav.current?.querySelector('[aria-current]')?.focus({ preventScroll: true }) }, [])
  // 在分类里按上下键换一页，和系统设置一样。
  const key = e => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const box = e.currentTarget
    const at = pages.indexOf(now), next = pages[(at + (e.key === 'ArrowDown' ? 1 : pages.length - 1)) % pages.length]
    selectPage(next.key)
    requestAnimationFrame(() => box.querySelector(`[data-page="${next.key}"]`)?.focus())
  }
  return html`<${Modal} title="设置" onClose=${close} size="preferences" bare>
    <nav aria-label="设置分类" ref=${nav} onKeyDown=${key}>
      <h2>设置</h2>
      ${sections.map(([title, list]) => html`<h3 key=${title}>${title}</h3>${list.map(p => html`<button key=${p.key} data-page=${p.key} aria-current=${page === p.key ? 'page' : undefined}
        onClick=${() => selectPage(p.key)}><${Icon} name=${p.icon} size=${17}/>${p.key}</button>`)}`)}
    </nav>
    <section>
      <header><div class="in"><div><h2>${page}</h2><p>${now.blurb}</p></div>${now.tools && html`<${now.tools}/>`}</div><button class="tool" onClick=${close} aria-label="关闭设置" data-tip="关闭（Esc）"><${Icon} name="close"/></button></header>
      <div class="preferences-page" key=${page}><${now.body}/></div>
    </section>
  </${Modal}>`
}
