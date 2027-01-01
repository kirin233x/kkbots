// 附件：加进输入框、显示在消息里、点开看大图。
import { html } from '../vendor/preact-htm.js'
import { store, set, act, changed, toast } from './store.js'
import { Icon, Modal } from './ui.js'
import { Items } from './motion.js'

const LIMIT = 30 << 20
const isImage = f => /^image\/(png|jpeg|gif|webp|bmp)$/.test(f.type)

export const size = n => n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' MB' : n >= 1024 ? (n >> 10) + ' KB' : n + ' B'
export const pendingFiles = chat => store.files[chat] || []

// 太大的图先缩小，模型看不了也没必要看那么细。系统能认的格式（如 HEIC）顺便转成 JPEG。
async function shrink(file) {
  if (!file.type.startsWith('image/') || file.type === 'image/gif' || file.type === 'image/svg+xml') return file
  const plain = /^image\/(png|jpeg|webp)$/.test(file.type)
  const url = URL.createObjectURL(file)
  try {
    const img = await new Promise((resolve, reject) => { const i = new Image(); i.onload = () => resolve(i); i.onerror = reject; i.src = url })
    const scale = Math.min(1, 2400 / Math.max(img.naturalWidth, img.naturalHeight))
    if (plain && scale === 1 && file.size < 3 << 20) return file
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(img.naturalWidth * scale)
    canvas.height = Math.round(img.naturalHeight * scale)
    const g = canvas.getContext('2d')
    g.fillStyle = '#fff'
    g.fillRect(0, 0, canvas.width, canvas.height)
    g.drawImage(img, 0, 0, canvas.width, canvas.height)
    const blob = await new Promise(r => canvas.toBlob(r, 'image/jpeg', .9))
    return blob ? new File([blob], file.name.replace(/\.\w+$/, '') + '.jpg', { type: 'image/jpeg' }) : file
  } catch {
    return file // 解不开就原样发
  } finally {
    URL.revokeObjectURL(url)
  }
}

const base64 = file => new Promise((resolve, reject) => {
  const r = new FileReader()
  r.onload = () => resolve(r.result.slice(r.result.indexOf(',') + 1))
  r.onerror = () => reject(r.error)
  r.readAsDataURL(file)
})

let serial = 0

export async function addFiles(chat, list) {
  const room = 10 - pendingFiles(chat).length
  if (list.length > room) toast('一次最多发 10 个文件')
  await Promise.all([...list].slice(0, Math.max(room, 0)).map(async raw => {
    if (raw.size > LIMIT) return toast(`「${raw.name}」超过 30 MB`)
    if (!raw.size) return toast(`「${raw.name}」是空的，或者是个文件夹`)
    const item = { key: 'f' + ++serial, name: raw.name || '图片.png', size: raw.size, type: raw.type, busy: true }
    store.files[chat] = [...pendingFiles(chat), item]
    changed()
    const file = await shrink(raw)
    let out = false
    try {
      out = await act('upload', { name: file.name || item.name, data: await base64(file) })
    } catch { toast(`读不了「${item.name}」`) }
    if (out) Object.assign(item, out, { busy: false })
    else store.files[chat] = pendingFiles(chat).filter(f => f !== item)
    changed()
  }))
}

export const removeFile = (chat, item) => { store.files[chat] = pendingFiles(chat).filter(f => f !== item); changed() }

// Tray 是输入框里还没发出去的附件。
export const Tray = ({ chat }) => html`<div class="tray"><${Items} items=${pendingFiles(chat).map(f => ({ ...f, id: f.key, file: f }))} render=${x => html`<div class=${'pack' + (x.busy ? ' busy' : '')}>
  ${!x.busy && isImage(x) ? html`<img src=${'/files/' + x.file.id} alt=""/>` : html`<span class="glyph"><${Icon} name="file" size=${18}/></span>`}
  <span class="pack-name"><b title=${x.name}>${x.name}</b><small>${x.busy ? '正在加…' : size(x.size)}</small></span>
  <button class="tool" aria-label=${'去掉 ' + x.name} onClick=${() => removeFile(chat, x.file)}><${Icon} name="close" size=${14}/></button>
</div>`}/></div>`

// Files 是消息里的附件。
export function Files({ list }) {
  if (!list?.length) return null
  const images = list.filter(isImage), rest = list.filter(f => !isImage(f))
  return html`<div class="files-in">
    ${images.length > 0 && html`<div class=${'pics' + (images.length > 1 ? ' many' : '')}>${images.map(f => html`<button key=${f.id} class="pic" aria-label=${'看大图 ' + f.name} onClick=${() => set({ modal: { type: 'image', file: f } })}><img src=${'/files/' + f.id} alt=${f.name} loading="lazy"/></button>`)}</div>`}
    ${rest.map(f => {
      const inner = html`<span class="glyph"><${Icon} name="file" size=${18}/></span><span class="pack-name"><b title=${f.name}>${f.name}</b><small>${size(f.size)}</small></span>`
      return store.host ? html`<button key=${f.id} class="pack" aria-label=${'打开 ' + f.name} onClick=${() => act('openFile', { id: f.id })}>${inner}</button>` : html`<a key=${f.id} class="pack" href=${'/files/' + f.id} download=${f.name}>${inner}</a>`
    })}
  </div>`
}

// Picture 是看大图的窗口。
export const Picture = ({ file, close }) => html`<${Modal} title=${file.name} onClose=${close} size="picture" bare=${true}>
  <img src=${'/files/' + file.id} alt=${file.name} onClick=${close}/>
  <div class="caption"><span>${file.name}</span><span class="faint">${size(file.size)}</span>${store.host && html`<button class="quiet" onClick=${() => act('openFile', { id: file.id })}>用别的应用打开</button>`}<button class="quiet" autofocus onClick=${close}>关闭</button></div>
</${Modal}>`
