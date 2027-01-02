// 语音输入。桌面版用应用带的助手（系统自带的识别），网页版用浏览器的。
import { store, act } from './store.js'

const Browser = window.SpeechRecognition || window.webkitSpeechRecognition

export const canListen = () => !store.phone && (store.voice || !store.host && !!Browser)
// 网页版靠浏览器自己的识别，有没有全看浏览器。
export const browserVoice = () => !store.phone && !store.voice && !!Browser

const why = { 'not-allowed': '没有麦克风权限，在浏览器里允许一下', 'service-not-allowed': '这个浏览器不让用语音识别', 'audio-capture': '没找到麦克风', 'no-speech': '没听到声音', network: '语音识别连不上网络' }

// listen 开始听，on 收到 { text, level, ready, problem, done }。返回停下来的函数。
export function listen(chatId, on) {
  let over = false
  const tell = h => {
    if (over) return
    if (h.done) { over = true; window.removeEventListener('kkbots:voice', hear) }
    on(h)
  }
  const hear = e => tell(e.detail)
  if (store.voice) {
    window.addEventListener('kkbots:voice', hear)
    act('listen', { chatId }).then(ok => ok || tell({ done: true }))
    return () => act('hush', {})
  }
  const r = new Browser()
  r.lang = 'zh-CN'
  r.continuous = r.interimResults = true
  r.onstart = () => tell({ ready: true })
  r.onresult = e => tell({ text: [...e.results].map(x => x[0].transcript).join('') })
  r.onerror = e => e.error !== 'aborted' && tell({ problem: why[e.error] || '没听清，再试一次' })
  r.onend = () => tell({ done: true })
  r.start()
  return () => r.stop()
}
