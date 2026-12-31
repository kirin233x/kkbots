// 生成应用图标和菜单栏图标：node scripts/icons.js
const { chromium } = require('playwright')
const fs = require('fs')

const face = (x, y, r, fill, eye) => `
  <rect x="${x - r}" y="${y - r}" width="${2 * r}" height="${2 * r}" rx="${r * 0.72}" fill="${fill}"/>
  <rect x="${x - r * 0.46}" y="${y - r * 0.28}" width="${r * 0.22}" height="${r * 0.56}" rx="${r * 0.11}" fill="${eye}"/>
  <rect x="${x + r * 0.24}" y="${y - r * 0.28}" width="${r * 0.22}" height="${r * 0.56}" rx="${r * 0.11}" fill="${eye}"/>`

const app = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#262a3a"/><stop offset="1" stop-color="#0f1015"/></linearGradient>
  </defs>
  <rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>
  ${face(360, 420, 148, '#8b7cf6', '#15131f')}
  ${face(668, 452, 122, '#3fb68b', '#0e1c16')}
  ${face(516, 680, 136, '#f0a04b', '#221708')}
</svg>`

const tray = `<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <mask id="m"><rect width="44" height="44" fill="#fff"/>
    <rect x="15" y="17" width="4" height="10" rx="2" fill="#000"/><rect x="25" y="17" width="4" height="10" rx="2" fill="#000"/></mask>
  <rect x="6" y="6" width="32" height="32" rx="12" fill="#000" mask="url(#m)"/>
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
