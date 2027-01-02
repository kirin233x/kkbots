import { html, render, useEffect, Component } from '../vendor/preact-htm.js'
import { store, useStore, changed, set, act, select, start, chat, chatName, ordered, load, waiting } from './store.js'
import { Sidebar } from './sidebar.js'
import { Chat, Unfold } from './chat.js'
import { Panel } from './panel.js'
import { Card } from './cards.js'
import { Dialogs } from './dialogs.js'
import { Create } from './create.js'
import { ConfirmHost, Toasts, Icon, confirm } from './ui.js'
import { Items, Presence, Roll } from './motion.js'
import { Menus } from './menu.js'
import { Home, Lost, Offline, startPhone, layered } from './phone.js'

function Inbox() {
  const cards = store.state.cards
  useEffect(() => {
    for (const id of new Set(cards.map(c => c.chatId))) if (!store.messages[id]) load(id)
  }, [cards])
  const reviews = cards.filter(k => k.kind === 'review')
  const passAll = async () => {
    if (await confirm('全部通过', `把等你验收的 ${reviews.length} 件都通过，改动合进你的目录。`, '全部通过')) for (const k of reviews) await act('approveTask', { id: k.taskId })
  }
  const go = k => { select(k.chatId); setTimeout(() => document.getElementById(k.id)?.scrollIntoView({ block: 'center' }), 250) }
  return html`<section class="chat">
    <header class="top"><${Unfold}/><span class="title">等你处理</span><span class="spacer"></span>${reviews.length > 1 && html`<button onClick=${passAll}>${`全部通过（${reviews.length} 件）`}</button>`}</header>
    <div class="stage"><div class="page from-top"><div class="scroller"><div class="messages"><div class="column stack">
      <${Items} items=${[...cards].reverse()} ms=${420} render=${k => {
        const m = store.messages[k.chatId]?.find(x => x.id === k.id)
        return html`<div class="inbox-item">
          <button class="link" onClick=${() => go(k)}>${chatName(chat(k.chatId))}<${Icon} name="right" size=${13}/></button>
          ${m && html`<${Card} m=${m}/>`}
        </div>`
      }}/>
    </div></div></div>
    <${Presence}>${!cards.length && html`<div class="all-clear"><${Icon} name="check" size=${44} draw=${true}/><p>都处理完了</p></div>`}</${Presence}>
    </div></div>
  </section>`
}

// 窗口不够三栏时，打开面板就把侧栏收起来，消息和验收按钮不被挡住。
const tight = () => innerWidth > 760 && innerWidth <= 1040

// Still 让看不见的那半边先停着不画：手机上首页和聊天叠在一起，只有一个看得见。
class Still extends Component {
  shouldComponentUpdate(next) { return next.live || this.props.live }
  render() { return this.props.children }
}

function App() {
  useStore()

  useEffect(() => {
    const key = e => {
      if (e.isComposing || e.keyCode === 229) return
      const mod = e.metaKey || e.ctrlKey
      if (e.key === 'Escape') {
        if (e.defaultPrevented) return
        if (store.confirm) { store.confirm.resolve(false); set({ confirm: null }) }
        else if (store.modal) set({ modal: null })
        else if (store.create) set({ create: null })
        else if (store.sidebar) set({ sidebar: false })
        else if (store.panel && !/INPUT|TEXTAREA/.test(document.activeElement?.tagName)) set({ panel: null })
        return
      }
      if (!mod || !store.state || store.confirm || store.create) return
      if (e.key.toLowerCase() === 'k') { e.preventDefault(); set({ modal: store.modal?.type === 'switcher' ? null : { type: 'switcher' } }) }
      else if (e.key === ',') { e.preventDefault(); set({ modal: { type: 'settings' } }) }
      else if (e.key === '\\') { e.preventDefault(); set({ folded: !store.folded }) }
      else if (e.key === '.') { e.preventDefault(); if (store.chat) act('stop', { chatId: store.chat }) }
      else if (/^[1-9]$/.test(e.key)) {
        const c = ordered()[+e.key - 1]
        if (c) { e.preventDefault(); select(c.id) }
      }
    }
    // 拖进来的文件不能让页面跳走。
    const drop = e => e.preventDefault()
    window.addEventListener('keydown', key)
    window.addEventListener('resize', changed)
    window.addEventListener('dragover', drop)
    window.addEventListener('drop', drop)
    return () => {
      window.removeEventListener('keydown', key)
      window.removeEventListener('resize', changed)
      window.removeEventListener('dragover', drop)
      window.removeEventListener('drop', drop)
    }
  }, [])

  const count = store.state && waiting().length
  useEffect(() => { document.title = count ? `(${count}) kkbots` : 'kkbots' }, [count])

  // 桌面收起弹窗就能接着打字。手机上别抢焦点，否则点搜索结果也会弹出键盘，拦住返回键。
  const behind = !!(store.modal || store.confirm || store.create)
  useEffect(() => {
    if (!store.phone && !behind && document.activeElement?.closest('.leaving')) document.querySelector('.composer textarea')?.focus({ preventScroll: true })
  }, [behind])

  useEffect(() => { if (store.phone) startPhone() }, [store.phone])
  useEffect(layered)

  if (!store.ready) return html`${store.lost && html`<${Lost} retry=${store.lost.retry}/>`}<${Toasts}/>`
  const c = chat(store.chat)
  const panel = store.view === 'chat' && c && store.panel
  return html`<div class=${'layout' + (panel ? ' with-panel' : '') + (store.folded || panel && tight() ? ' folded' : '')} inert=${behind}>
      ${store.phone ? html`<${Still} live=${store.home || store.peek}><${Home}/></${Still}>` : html`<${Sidebar}/>`}
      <${Presence}>${store.sidebar && html`<div class="scrim" onClick=${() => set({ sidebar: false })}></div>`}</${Presence}>
      <main class=${'sheet' + (store.home ? ' away' : '')} inert=${store.phone && store.home}>
        ${store.phone && html`<${Offline}/>`}
        <${Still} live=${!store.phone || !store.home || store.peek}>${store.view === 'inbox' ? html`<${Inbox} key="inbox"/>` : c ? html`<${Chat} key="chat" c=${c}/>` : html`<section class="chat" key="none"><header class="top"><${Unfold}/></header><div class="all-clear"><p>还没有成员</p>
          <button class="primary" onClick=${() => set({ create: {} })}>新建 bot</button></div></section>`}</${Still}>
      </main>
      <${Presence} ms=${380}>${panel && html`<${Panel} c=${c} kind=${panel}/>`}</${Presence}>
    </div>
    <${Presence} ms=${760}>${store.create && html`<${Create}/>`}</${Presence}>
    <${Dialogs}/>
    <${Menus}/>
    <${ConfirmHost}/>
    <${Toasts}/>`
}

start()
const root = document.getElementById('root')
root.textContent = ''
render(html`<${App}/>`, root)
