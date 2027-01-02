import assert from 'node:assert/strict'
import test from 'node:test'

globalThis.window = { addEventListener() {} }
globalThis.matchMedia = () => ({ matches: false })
globalThis.CSS = { supports: () => false }
globalThis.document = { documentElement: { style: { setProperty() {} } } }
const { Markdown } = await import('../../frontend/js/markdown.js')

function paragraph(text) {
  return Markdown({ text }).props.children[0].props.children
}

test('local file links render their label without a navigation target', () => {
  const [, local] = paragraph('[main.go](file:///Users/example/My%20Project/main.go)')
  assert.equal(local.type, 'span')
  assert.deepEqual(local.props, { children: 'main.go' })
})

test('named and bare web links still render as clickable anchors', () => {
  const [, named, , bare] = paragraph('[Docs](http://example.com/docs) https://example.com')
  for (const [link, href] of [[named, 'http://example.com/docs'], [bare, 'https://example.com']]) {
    assert.equal(link.type, 'a')
    assert.equal(link.props.href, href)
    assert.equal(typeof link.props.onClick, 'function')
  }
  assert.deepEqual(named.props.children, ['Docs'])
  assert.equal(bare.props.children, 'https://example.com')
})
