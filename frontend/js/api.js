// 和应用通信。网页版用事件流，桌面版用 Wails 事件。

import { native } from './phone.js'

let runtime = null

export async function call(method, body) {
  const res = await fetch('/api/' + method, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body || {}),
  })
  if (!res.ok) throw new Error((await res.text()).trim() || res.statusText)
  const out = await res.json()
  if (!out.ok) throw new Error(out.error)
  return out.data
}

export async function connect(onEvent, onSync, onOnline) {
  const first = await call('state')
  if (first.host) {
    runtime = await import('/wails/runtime.js')
    runtime.Events.On('kkbots', e => onEvent(e.data))
    runtime.Events.On('kkbots:open', e => onEvent({ type: 'open', chatId: e.data }))
    runtime.Events.On('kkbots:voice', e => dispatchEvent(new CustomEvent('kkbots:voice', { detail: e.data })))
    onSync(first)
    return first
  }
  onSync(first)
  let es, timer
  const open = () => {
    clearTimeout(timer)
    es?.close()
    es = new EventSource('/api/events')
    es.onmessage = e => onEvent(JSON.parse(e.data))
    es.onopen = async () => {
      try { onSync(await call('state')); onOnline(true) } catch { onOnline(false) }
    }
    es.onerror = () => {
      onOnline(false)
      // 对方明确回绝时浏览器不再自己重连。
      if (es.readyState === 2) { clearTimeout(timer); timer = setTimeout(open, 1500) }
    }
  }
  open()
  // 手机从后台回来，旧连接可能已经断了自己还不知道。
  if (first.phone) document.addEventListener('visibilitychange', () => { if (!document.hidden) open() })
  return first
}

export function openExternal(url) {
  if (runtime) runtime.Browser.OpenURL(url)
  else if (native('open', { url })) return
  else window.open(url, '_blank', 'noopener,noreferrer')
}

// 没接住的文件拖放会让整个页面跳走。
for (const type of ['dragover', 'drop']) window.addEventListener(type, e => e.preventDefault())

export async function copy(text) {
  if (runtime) await runtime.Clipboard.SetText(text)
  else await navigator.clipboard.writeText(text)
}
