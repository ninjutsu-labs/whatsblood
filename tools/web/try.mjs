#!/usr/bin/env node
// The demo in a real browser that nobody sees: opens a chat, writes, takes letters back, sends, changes the theme, looks for a message and
// leaves, once as a computer and once as a phone. About 10 s. Needs Chrome or Chromium (CHROME says where) and nothing else.
//
//   tools/web/build.sh && node tools/web/try.mjs [FOLDER FOR PICTURES]
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, extname, join } from 'node:path'

const built = new URL('../../build/web/', import.meta.url).pathname
const pictures = process.argv[2]
if (pictures) mkdirSync(pictures, { recursive: true })
const sleep = ms => new Promise(go => setTimeout(go, ms))

const PAGE = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Demo</title>
<style>body{margin:0}#demo{position:relative;height:640px}</style><div id="demo" role="application" aria-label="Demo"></div><button id="after">After</button>
<div style="height:2000px"></div><script type="module">
import { loadDemo, openDemo } from './window.js'
try {
  const began = performance.now()
  window.demo = await openDemo(document.getElementById('demo'), await loadDemo('demo.wasm'), { leave: () => document.getElementById('after').focus() })
  window.took = performance.now() - began
} catch (x) { window.failed = String(x.stack || x) }
</script></html>`
const KINDS = { '.js': 'text/javascript', '.wasm': 'application/wasm', '.gz': 'application/gzip' }
const asked = []
const server = createServer((q, r) => {
  asked.push(q.url)
  if (q.url === '/') return r.writeHead(200, { 'content-type': 'text/html' }).end(PAGE)
  const file = join(built, basename(q.url))
  if (!existsSync(file)) return r.writeHead(404).end()
  r.writeHead(200, { 'content-type': KINDS[extname(file)] ?? 'text/plain' }).end(readFileSync(file))
}).listen(0, '127.0.0.1')
await new Promise(go => server.on('listening', go))

const chrome = [process.env.CHROME, '/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser'].find(x => x && existsSync(x))
if (!chrome) { console.log('NOT OK: no Chrome found, fix: say in CHROME where it is'); process.exit(1) }
const home = mkdtempSync(join(tmpdir(), 'wb-web-'))
const browser = spawn(chrome, ['--headless', '--no-sandbox', '--disable-gpu', '--no-first-run', '--disable-background-networking', `--user-data-dir=${home}`, '--remote-debugging-pipe'],
  { stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe'] })

// The browser speaks JSON with a zero behind each message.
let next = 0, rest = '', wrong = []
const open = new Map()
browser.stdio[4].on('data', part => {
  const all = (rest + part).split('\0')
  rest = all.pop()
  for (const m of all.map(JSON.parse)) {
    if (m.id) { const { go, no } = open.get(m.id); open.delete(m.id); m.error ? no(Error(m.error.message)) : go(m.result) }
    if (m.method === 'Runtime.exceptionThrown') wrong.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text)
    if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') wrong.push(m.params.args.map(a => a.value ?? a.description).join(' '))
  }
})
const call = (method, params = {}, sessionId) => new Promise((go, no) => { open.set(++next, { go, no }); browser.stdio[3].write(JSON.stringify({ id: next, method, params, sessionId }) + '\0') })

async function page(width, height, phone, story) {
  const { targetId } = await call('Target.createTarget', { url: 'about:blank' })
  const { sessionId } = await call('Target.attachToTarget', { targetId, flatten: true })
  const say = (method, params) => call(method, params, sessionId)
  await say('Runtime.enable'); await say('Page.enable')
  await say('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: phone ? 2 : 1, mobile: phone })
  await say('Emulation.setTouchEmulationEnabled', { enabled: phone })
  await say('Page.navigate', { url: `http://127.0.0.1:${server.address().port}/` })
  const ask = async expression => (await say('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true })).result.value
  /** Waits until this is true in the page. */
  const until = async (what, expression) => {
    for (let i = 0; i < 100; i++) { if (await ask(expression)) return; await sleep(50) }
    throw Error(`${what} (waited 5 s for ${expression})`)
  }
  await until('the demo starts', 'window.took || window.failed')
  const failed = await ask('window.failed')
  if (failed) throw Error(failed)
  const mouse = (type, x, y) => say('Input.dispatchMouseEvent', { type, x, y, button: type === 'mouseMoved' ? 'none' : 'left', clickCount: 1 })
  const tools = {
    ask, until,
    click: async (x, y) => { await mouse('mouseMoved', x, y); await mouse('mousePressed', x, y); await mouse('mouseReleased', x, y) },
    tap: async (x, y) => { await say('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] }); await say('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] }) },
    drag: async (x, from, to) => {
      await say('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y: from }] })
      for (let i = 1; i <= 8; i++) { await say('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: from + (to - from) * i / 8 }] }); await sleep(16) }
      await say('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
    },
    key: async (key, code, modifiers = 0) => {
      const same = { key, code: key, windowsVirtualKeyCode: code, modifiers }
      await say('Input.dispatchKeyEvent', { type: 'rawKeyDown', ...same }); await say('Input.dispatchKeyEvent', { type: 'keyUp', ...same })
    },
    // As a keyboard with any letters does it, or a paste.
    write: text => say('Input.insertText', { text }),
    compose: text => say('Input.imeSetComposition', { text, selectionStart: text.length, selectionEnd: text.length }),
    /** Where something with this name is, in the page. */
    place: async name => { const at = await ask(`(() => { const x = [...document.querySelectorAll('#demo [role]')].find(x => x.ariaLabel?.includes(${JSON.stringify(name)})); if (!x) return null; const r = x.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`); if (!at) throw Error(`nothing is called ${name}`); return at },
    shot: async name => { if (pictures) writeFileSync(join(pictures, `${name}.png`), Buffer.from((await say('Page.captureScreenshot')).data, 'base64')) },
  }
  try { await story(tools) } catch (x) { await tools.shot(`wrong-${story.name}`); throw x }
  await call('Target.closeTarget', { targetId })
  return tools
}

const FIELD = `document.querySelector('#demo textarea').value`
const shows = text => `[...document.querySelectorAll('#demo div')].some(x => (x.ariaLabel ?? x.textContent).includes(${JSON.stringify(text)}))`
const same = (what, got, wanted) => { if (got !== wanted) throw Error(`${what}: got ${JSON.stringify(got)}, not ${JSON.stringify(wanted)}`) }

async function computer({ ask, until, click, key, write, compose, place, shot }) {
  await until('the list of chats', shows('Night Owls'))
  await click(...await place('Night Owls'))
  await until('the message field', `document.activeElement.tagName === 'TEXTAREA' && !!document.activeElement.ariaLabel`)
  await write('Grüße 🦇xy')
  await key('Backspace', 8); await key('Backspace', 8)
  await until('Backspace', `${FIELD} === 'Grüße 🦇'`)
  await key('Backspace', 8)
  same('one Backspace takes a whole emoji', await ask(FIELD), 'Grüße ')
  await compose('にほ')
  await until('an input method', `${FIELD} === 'Grüße にほ'`)
  await write('日本')
  await until('its last word', `${FIELD} === 'Grüße 日本'`)
  await key('Enter', 13)
  await until('the field is empty after sending', `${FIELD} === ''`)
  await until('the message in the chat', shows('Grüße 日本'))
  await shot('computer')

  const colour = `(() => { const c = document.querySelector('#demo canvas'); return [...c.getContext('2d').getImageData(c.width - 30, c.height / 2, 1, 1).data].join() })()`
  const before = await ask(colour)
  await click(...await place('Change theme'))
  await until('another theme', `${colour} !== ${JSON.stringify(before)}`)

  await key('k', 75, 2)
  await until('the search has the keyboard', `document.activeElement.ariaLabel?.startsWith('Search')`)
  await write('snacks')
  await until('the search finds a message', shows('snacks'))
  await shot('search')
  await key('Escape', 27); await key('Escape', 27); await key('Escape', 27)
  await until('Escape leads out', `document.activeElement.id === 'after'`)
}

async function phone({ ask, until, tap, drag, write, key, place, shot }) {
  await until('the list of chats', shows('Night Owls'))
  await drag(250, 500, 150); await drag(250, 500, 150); await drag(250, 500, 150); await drag(250, 500, 150)
  await until('the page goes on where the list ends', 'scrollY > 50')
  await ask('scrollTo(0, 0)')
  for (let i = 0; i < 4; i++) await drag(250, 200, 550)
  await ask('scrollTo(0, 0)')
  await shot('phone-list')
  await tap(...await place('Night Owls'))
  await until('the chat alone', `!${shows('All filters and lists')} && ${shows('Night Owls')}`)
  await sleep(300)
  await shot('phone-chat')
  await tap(...await ask(`(() => { const r = document.querySelector('#demo textarea').getBoundingClientRect(); return [r.x + 40, r.y + r.height / 2] })()`))
  await until('a tap brings the keyboard', `document.activeElement.tagName === 'TEXTAREA'`)
  await write('Boo')
  await key('Enter', 13)
  await until('the message in the chat', shows('Boo'))
  await shot('phone-sent')
  await tap(...await place('Back'))
  await until('the list again', shows('All filters and lists'))
  await tap(...await place('Settings'))
  await until('the settings', shows('Enter key'))
  await sleep(400)
  await shot('phone-settings')
}

let code = 0
try {
  await Promise.all([page(1100, 800, false, computer), page(390, 760, true, phone)])
  if (wrong.length) throw Error(`the page complained: ${wrong.join('; ')}`)
  const foreign = asked.filter(x => !['/', '/window.js', '/demo.wasm.gz', '/favicon.ico'].includes(x))
  if (foreign.length) throw Error(`the page asked for ${foreign.join(', ')}`)
  console.log('OK: the demo runs in the page, on a computer and on a phone, next: look at the pictures')
} catch (x) {
  console.log(`NOT OK: ${x.message}${wrong.length ? `\n${wrong.slice(0, 3).join('\n')}` : ''}, fix: run it with a folder and look at the pictures`)
  code = 1
}
browser.kill(); server.close()
await new Promise(go => { browser.on('exit', go); setTimeout(go, 3000) })
rmSync(home, { recursive: true, force: true, maxRetries: 5 })
process.exit(code)
