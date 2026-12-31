// 很小的代码高亮。只认注释、字符串、数字、关键字、函数、类型，够看清结构就行。
import { html } from '../vendor/preact-htm.js'

const set = s => new Set(s.split(' '))
const c = 'if else for while do switch case break continue return new try catch finally throw default const static import export package class interface struct enum true false null void this super public private protected async await yield in of'
const words = {
  js: set(c + ' var let function typeof instanceof extends implements from as undefined delete type readonly declare namespace abstract satisfies keyof'),
  go: set(c + ' func var type range map chan go defer select fallthrough nil make append len cap string int int64 bool byte error any'),
  py: set('def class if elif else for while return import from as with try except finally raise pass break continue lambda yield in is not and or None True False self async await global nonlocal assert del match case'),
  sh: set('if then else elif fi for while do done case esac function in return export local set unset exit cd echo source sudo'),
  sql: set('select from where insert into values update set delete create table alter drop index join left right inner outer on group by order having limit offset and or not null is in as distinct union all primary key default count sum avg min max'),
  rs: set(c + ' fn let mut pub use mod impl trait match loop move ref self Self crate where dyn Some None Ok Err'),
}
const family = { javascript: 'js', jsx: 'js', ts: 'js', tsx: 'js', typescript: 'js', mjs: 'js', vue: 'js', java: 'js', kotlin: 'js', kt: 'js', swift: 'js', c: 'js', cpp: 'js', cs: 'js', php: 'js', dart: 'js', golang: 'go', python: 'py', bash: 'sh', shell: 'sh', zsh: 'sh', console: 'sh', rust: 'rs', yml: 'yaml', htm: 'html', xml: 'html', svg: 'html', scss: 'css', less: 'css', patch: 'diff', jsonc: 'json' }

const str = String.raw`"(?:\\.|[^"\\\n])*"?|'(?:\\.|[^'\\\n])*'?|` + '`(?:\\\\.|[^`\\\\])*`?'
const slash = String.raw`\/\/.*|\/\*[\s\S]*?(?:\*\/|$)`
const hash = String.raw`(?<![\w$&])#.*`
const code = (comment, flags = 'g') => new RegExp(`(${comment})|(${str})|(\\b\\d[\\w.]*)|([A-Za-z_$][\\w$]*)|([{}()\\[\\];,.:=<>+\\-*/%!&|?^~]+)`, flags)
const tag = (kind, text) => html`<i class=${'t-' + kind}>${text}</i>`

function words2(src, lang, re) {
  const known = words[lang]
  const out = []
  let last = 0
  for (const m of src.matchAll(re)) {
    out.push(src.slice(last, m.index))
    last = m.index + m[0].length
    const next = src.slice(last, last + 24)
    if (m[1]) out.push(tag('comment', m[0]))
    else if (m[2]) out.push(tag('string', m[0]))
    else if (m[3]) out.push(tag('number', m[0]))
    else if (m[5]) out.push(tag('mark', m[0]))
    else if (known.has(lang === 'sql' ? m[0].toLowerCase() : m[0])) out.push(tag('key', m[0]))
    else if (/^\s*\(/.test(next)) out.push(tag('call', m[0]))
    else if (/^[A-Z][a-z]/.test(m[0])) out.push(tag('type', m[0]))
    else out.push(m[0])
  }
  out.push(src.slice(last))
  return out
}

// rules 按顺序试，第一个命中的分组决定颜色。
function rules(src, re, kinds) {
  const out = []
  let last = 0
  for (const m of src.matchAll(re)) {
    out.push(src.slice(last, m.index))
    last = m.index + m[0].length
    out.push(tag(kinds[m.slice(1).findIndex(x => x !== undefined)], m[0]))
  }
  out.push(src.slice(last))
  return out
}

export function highlight(src, name) {
  const lang = family[name?.toLowerCase()] || name?.toLowerCase()
  if (src.length > 20000) return src
  switch (lang) {
    case 'js': case 'go': case 'rs': return words2(src, lang, code(slash))
    case 'py': return words2(src, lang, code(hash))
    case 'sql': return words2(src, lang, code('--.*'))
    case 'sh': return rules(src, new RegExp(`(${hash})|(${str})|(\\$\\{?[\\w@#?*]+\\}?)|((?<=^\\s*(?:\\$ )?|[|;&]\\s*)[\\w./-]+)|((?<=\\s)--?[\\w-]+)`, 'gm'), ['comment', 'string', 'type', 'call', 'number'])
    case 'json': return rules(src, /("(?:\\.|[^"\\])*"(?=\s*:))|("(?:\\.|[^"\\])*"?)|(\b(?:true|false|null)\b)|(-?\b\d[\d.eE+-]*)|(\/\/.*)/g, ['call', 'string', 'key', 'number', 'comment'])
    case 'yaml': case 'toml': case 'ini': case 'env': return rules(src, /((?<![\w])#.*)|(^\s*(?:- )?[\w.-]+(?=\s*[:=]))|("[^"\n]*"?|'[^'\n]*'?)|(\b(?:true|false|null)\b)|(\b\d[\d.]*\b)|(^\[.*\])/gm, ['comment', 'call', 'string', 'key', 'number', 'type'])
    case 'css': return rules(src, /(\/\*[\s\S]*?(?:\*\/|$))|("[^"\n]*"?|'[^'\n]*'?)|([\w-]+(?=\s*:[^:{}]*[;}\n]))|(#[\da-fA-F]{3,8}\b|\b\d[\w.%]*)|([.#@&][\w-]+)/g, ['comment', 'string', 'call', 'number', 'type'])
    case 'html': return rules(src, /(<!--[\s\S]*?(?:-->|$))|(<\/?[\w-]+|\/?>)|("[^"]*"?)|([\w:@-]+(?==))/g, ['comment', 'key', 'string', 'call'])
    case 'diff': return src.split('\n').map(l => html`<span class=${'diff-line ' + (/^\+(?!\+\+)/.test(l) ? 'add-line' : /^-(?!--)/.test(l) ? 'cut-line' : /^@@/.test(l) ? 't-type' : '')}>${l}</span>`)
  }
  return src
}
