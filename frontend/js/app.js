import { html, render, useEffect } from '../vendor/preact-htm.js'
import { store, useStore, set, act, select, start, chat, name, load } from './store.js'
import { Sidebar } from './sidebar.js'
import { Chat } from './chat.js'
import { Panel } from './panel.js'
import { Card } from './cards.js'
import { Dialogs } from './dialogs.js'
import { ConfirmHost, Toasts, Icon } from './ui.js'

function Inbox() {
  const cards = store.state.cards
  useEffect(() => {
    for (const id of new Set(cards.map(c => c.chatId))) if (!store.messages[id]) load(id)
  }, [cards])
  const sorted = [...cards].reverse()
  return html`<section class="chat">
    <header class="chat-head">
      <button class="ghost only-narrow" aria-label="会话列表" onClick=${() => set({ sidebar: !store.sidebar })}><${Icon} name="menu"/></button>
      <div class="title"><span><b>需要你处理</b><span class="muted small">${cards.length ? `${cards.length} 件事等你` : '没有待办'}</span></span></div>
    </header>
    <div class="scroll-wrap"><div class="messages"><div class="column top">
      ${!cards.length && html`<div class="empty"><div class="big">✓</div><h2>都处理完了</h2><p class="muted">需要授权、要你拍板、等你验收的事会出现在这里。</p></div>`}
      ${sorted.map(k => {
        const m = store.messages[k.chatId]?.find(x => x.id === k.id)
        return html`<div class="inbox-item" key=${k.id}>
          <button class="link" onClick=${() => { select(k.chatId); setTimeout(() => document.getElementById(k.id)?.scrollIntoView({ block: 'center' }), 250) }}>${chat(k.chatId)?.name} ›</button>
          ${m ? html`<${Card} m=${m}/>` : html`<div class="card pending"><div class="card-title">${k.title}</div></div>`}
        </div>`
      })}
    </div></div></div>
  </section>`
}

function App() {
  useStore()

  useEffect(() => {
    const key = e => {
      if (e.isComposing || e.keyCode === 229) return
      const mod = e.metaKey || e.ctrlKey
      if (e.key === 'Escape') {
        if (store.confirm || e.defaultPrevented) return // 确认框自己处理
        if (store.modal) set({ modal: null })
        else if (store.sidebar) set({ sidebar: false })
        else if (store.panel && !/INPUT|TEXTAREA/.test(document.activeElement?.tagName)) set({ panel: null })
        return
      }
      if (!mod || !store.state) return
      if (e.key.toLowerCase() === 'k') { e.preventDefault(); set({ modal: { type: 'switcher' } }) }
      else if (e.key === ',') { e.preventDefault(); set({ modal: { type: 'settings' } }) }
      else if (e.key === '.') { e.preventDefault(); if (store.chat) act('stop', { chatId: store.chat }) }
      else if (/^[1-9]$/.test(e.key)) {
        const c = store.state.chats.filter(c => c.kind === 'group').concat(store.state.chats.filter(c => c.kind === 'dm'))[+e.key - 1]
        if (c) { e.preventDefault(); select(c.id) }
      }
    }
    // 拖进来的文件不能让页面跳走。
    const drop = e => e.preventDefault()
    window.addEventListener('keydown', key)
    window.addEventListener('dragover', drop)
    window.addEventListener('drop', drop)
    return () => {
      window.removeEventListener('keydown', key)
      window.removeEventListener('dragover', drop)
      window.removeEventListener('drop', drop)
    }
  }, [])

  const count = store.state?.cards.length
  useEffect(() => { document.title = count ? `(${count}) kkbots` : 'kkbots' }, [count])

  if (!store.ready) return html`<div class="boot"><div class="face" style="--c:#8b7cf6"><i></i><i></i></div></div><${Toasts}/>`
  const c = chat(store.chat)
  return html`<div class=${'layout' + (store.panel && store.view === 'chat' ? ' with-panel' : '')}>
      <${Sidebar}/>
      ${store.sidebar && html`<div class="scrim" onClick=${() => set({ sidebar: false })}></div>`}
      ${store.view === 'inbox' ? html`<${Inbox}/>` : c ? html`<${Chat} c=${c}/>` : html`<section class="chat"><div class="empty"><h2>还没有会话</h2>
        <button class="primary" onClick=${() => set({ modal: { type: 'bot' } })}>新建 bot</button></div></section>`}
      ${store.view === 'chat' && c && html`<${Panel} c=${c}/>`}
    </div>
    <${Dialogs}/>
    <${ConfirmHost}/>
    <${Toasts}/>`
}

start()
const root = document.getElementById('root')
root.textContent = ''
render(html`<${App}/>`, root)
