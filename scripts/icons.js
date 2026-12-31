// 生成应用图标和菜单栏图标：node scripts/icons.js
const { chromium } = require('playwright')
const fs = require('fs')

// 和界面里的 bot 是同一套画法：一个平涂的形状加一双眼睛。
const outline = (cx, cy, r) => {
  let d = ''
  for (let i = 0; i <= 360; i++) {
    const t = i / 180 * Math.PI, k = r * (1 + 0.055 * Math.cos(8 * t))
    d += `${i ? 'L' : 'M'}${(cx + Math.cos(t) * k).toFixed(2)} ${(cy + Math.sin(t) * k).toFixed(2)}`
  }
  return d + 'Z'
}
const eyes = (cx, cy, r) => [-1, 1].map(s => `M${cx + s * r * 0.256} ${cy - r * 0.22}V${cy + r * 0.034}`).join('')

const app = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs><linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#2a2a2e"/><stop offset="1" stop-color="#101012"/></linearGradient></defs>
  <rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>
  <rect x="102" y="102" width="820" height="820" rx="183" fill="none" stroke="#fff" stroke-opacity=".09" stroke-width="4"/>
  <path d="${outline(512, 512, 250)}" fill="#f6f6f7"/>
  <path d="${eyes(512, 512, 250)}" fill="none" stroke="#131316" stroke-width="44" stroke-linecap="round"/>
</svg>`

// 菜单栏图标是单色模板图，系统会按深浅色自己上色。
const tray = `<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <mask id="m"><rect width="44" height="44" fill="#fff"/><path d="${eyes(22, 22, 16)}" stroke="#000" stroke-width="3.6" stroke-linecap="round"/></mask>
  <path d="${outline(22, 22, 16)}" fill="#000" mask="url(#m)"/>
</svg>`

;(async () => {
  const browser = await chromium.launch()
  for (const [svg, size, file] of [[app, 1024, 'build/appicon.png'], [tray, 44, 'build/trayicon.png']]) {
    const page = await browser.newPage({ viewport: { width: size, height: size } })
    await page.setContent(`<style>html,body{margin:0;background:transparent}</style>${svg}`)
    fs.writeFileSync(file, await page.screenshot({ omitBackground: true }))
    await page.close()
  }
  await browser.close()
})()
