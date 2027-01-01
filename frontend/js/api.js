// 和应用通信。网页版用事件流，桌面版用 Wails 事件。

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
  const es = new EventSource('/api/events')
  es.onmessage = e => onEvent(JSON.parse(e.data))
  es.onopen = async () => {
    onOnline(true)
    onSync(await call('state'))
  }
  es.onerror = () => onOnline(false)
  return first
}

export function openExternal(url) {
  if (runtime) runtime.Browser.OpenURL(url)
  else window.open(url, '_blank', 'noopener,noreferrer')
}

// 没接住的文件拖放会让整个页面跳走。
for (const type of ['dragover', 'drop']) window.addEventListener(type, e => e.preventDefault())

export async function copy(text) {
  if (runtime) await runtime.Clipboard.SetText(text)
  else await navigator.clipboard.writeText(text)
}
