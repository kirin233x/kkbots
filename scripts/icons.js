// 生成应用图标和菜单栏图标：node scripts/icons.js
const { chromium } = require('playwright')
const fs = require('fs')

// 三个交叠的色球，和界面里的头像是一套。
const orb = (id, x, y, r) => `
  <circle cx="${x}" cy="${y + 14}" r="${r}" fill="#000" opacity=".35" filter="url(#blur)"/>
  <circle cx="${x}" cy="${y}" r="${r}" fill="url(#${id})"/>`
const paint = (id, light, base, dark) => `<radialGradient id="${id}" cx=".32" cy=".26" r=".9">
  <stop offset="0" stop-color="${light}"/><stop offset=".5" stop-color="${base}"/><stop offset="1" stop-color="${dark}"/></radialGradient>`

const app = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#232328"/><stop offset="1" stop-color="#0b0b0d"/></linearGradient>
    <filter id="blur" x="-30%" y="-30%" width="160%" height="160%"><feGaussianBlur stdDeviation="20"/></filter>
    ${paint('v', '#e2ddff', '#8b7cf6', '#4a3ca8')}
    ${paint('g', '#d5f7e8', '#3fb68b', '#1c6a4d')}
    ${paint('o', '#ffe7c7', '#f0a04b', '#a65f17')}
  </defs>
  <rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>
  <rect x="102" y="102" width="820" height="820" rx="183" fill="none" stroke="#fff" stroke-opacity=".1" stroke-width="4"/>
  ${orb('v', 512, 372, 172)}
  ${orb('g', 385, 610, 172)}
  ${orb('o', 639, 610, 172)}
</svg>`

// 菜单栏图标是单色模板图，系统会按深浅色自己上色。
const tray = `<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <circle cx="22" cy="13" r="8.5" fill="#000"/><circle cx="12.5" cy="30" r="8.5" fill="#000"/><circle cx="31.500" cy="30" r="8.5" fill="#000"/>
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
