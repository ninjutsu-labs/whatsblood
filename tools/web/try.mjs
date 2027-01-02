#!/usr/bin/env node
// The web page in a real browser that nobody sees. Starts the demo in it, opens a chat, writes, takes letters back, sends, changes the
// theme, looks for a message and leaves, as a computer and as a phone. Then the page around it, also without its programs and without
// JavaScript. About 10 s. Needs Chrome or Chromium (CHROME says where) and nothing else.
//
//   tools/web/build.sh && node tools/web/try.mjs [FOLDER FOR PICTURES]
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { extname, join, normalize } from 'node:path'

const site = new URL('../../build/site/', import.meta.url).pathname
const pictures = process.argv[2]
if (pictures) mkdirSync(pictures, { recursive: true })
const sleep = ms => new Promise(go => setTimeout(go, ms))

const KINDS = { '.html': 'text/html', '.png': 'image/png', '.js': 'text/javascript', '.wasm': 'application/wasm', '.gz': 'application/gzip' }
const asked = []
const server = createServer((q, r) => {
  const [, mode, rest] = /^\/(\w+)\/(.*)$/.exec(q.url) ?? [], file = join(site, normalize('/' + (rest || 'index.html')))
  asked.push(`${mode} ${rest}`)
  if (!mode || !existsSync(file) || mode.startsWith('without') && /\.wasm/.test(rest)) return r.writeHead(404).end()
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
    if (m.method === 'Network.requestWillBeSent' && !/^(http:\/\/127\.0\.0\.1|data:|blob:)/.test(m.params.request.url)) wrong.push(`asked another server: ${m.params.request.url}`)
    if (m.method === 'Runtime.exceptionThrown') wrong.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text)
    if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') wrong.push(m.params.args.map(a => a.value ?? a.description).join(' '))
  }
})
const call = (method, params = {}, sessionId) => new Promise((go, no) => { open.set(++next, { go, no }); browser.stdio[3].write(JSON.stringify({ id: next, method, params, sessionId }) + '\0') })

async function page(width, height, phone, story) {
  const { targetId } = await call('Target.createTarget', { url: 'about:blank' })
  const { sessionId } = await call('Target.attachToTarget', { targetId, flatten: true })
  const say = (method, params) => call(method, params, sessionId)
  await say('Runtime.enable'); await say('Network.enable'); await say('Page.enable')
  await say('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: phone ? 2 : 1, mobile: phone })
  await say('Emulation.setTouchEmulationEnabled', { enabled: phone })
  if (story === withoutScript) await say('Emulation.setScriptExecutionDisabled', { value: true })
  await say('Page.navigate', { url: `http://127.0.0.1:${server.address().port}/${story.name}/` })
  const ask = async expression => (await say('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true })).result.value
  /** Waits until this is true in the page. */
  const until = async (what, expression) => {
    for (let i = 0; i < 100; i++) { if (await ask(expression)) return; await sleep(50) }
    throw Error(`${what} (waited 5 s for ${expression})`)
  }
  await until('the page', `document.readyState === 'complete' ${story === withoutScript ? '' : ` && !document.querySelector('.try').hidden`}`)
  if (asked.some(x => x.startsWith(`${story.name} demo/`))) throw Error('the page fetched the demo before anybody asked for it')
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
    /** A real key with a letter on it. */
    letter: async key => {
      const same = { key, code: `Key${key.toUpperCase()}`, windowsVirtualKeyCode: key.toUpperCase().charCodeAt(0) }
      await say('Input.dispatchKeyEvent', { type: 'keyDown', text: key, ...same }); await say('Input.dispatchKeyEvent', { type: 'keyUp', ...same })
    },
    // As a keyboard with any letters does it, or a paste.
    write: text => say('Input.insertText', { text }),
    compose: text => say('Input.imeSetComposition', { text, selectionStart: text.length, selectionEnd: text.length }),
    /** Where something with this name is, in the page. */
    place: async name => { const at = await ask(`(() => { const x = [...document.querySelectorAll('#demo [role]')].find(x => x.ariaLabel?.includes(${JSON.stringify(name)})); if (!x) return null; const r = x.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`); if (!at) throw Error(`nothing is called ${name}`); return at },
    shot: async name => { if (pictures) writeFileSync(join(pictures, `${name}.png`), Buffer.from((await say('Page.captureScreenshot')).data, 'base64')) },
  }
  try {
    if (![words, withoutScript].includes(story)) await ask(`document.querySelector('.try').click()`)
    await story(tools)
  } catch (x) { await tools.shot(`wrong-${story.name}`); throw x }
  await call('Target.closeTarget', { targetId })
  return tools
}

const FIELD = `document.querySelector('#demo textarea').value`
const shows = text => `[...document.querySelectorAll('#demo div')].some(x => (x.ariaLabel ?? x.textContent).includes(${JSON.stringify(text)}))`
const same = (what, got, wanted) => { if (got !== wanted) throw Error(`${what}: got ${JSON.stringify(got)}, not ${JSON.stringify(wanted)}`) }

const starts = async ({ ask, until }) => {
  await until('the demo starts', `!!document.querySelector('#demo canvas') && document.querySelector('#shot').hidden`)
  await ask(TOP)
}
const TOP = `document.querySelector('#demo').scrollIntoView()`

async function computer({ ask, until, click, key, letter, write, compose, place, shot }) {
  await starts({ ask, until })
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
  await until('Escape leads out', `document.activeElement.textContent === 'Close the demo'`)
  await ask('document.activeElement.click()')
  await until('the picture is back', `!document.querySelector('#shot').hidden && !document.querySelector('#demo canvas')`)

  // Once more: nothing of the first one may still listen.
  await ask(`document.querySelector('.try').click()`)
  await starts({ ask, until })
  await key('k', 75, 2)
  await until('the search has the keyboard once more', `document.activeElement.ariaLabel?.startsWith('Search')`)
  await letter('o'); await letter('w')
  await until('letters of a real keyboard', `${FIELD} === 'ow'`)
  await key('Escape', 27)
  await until('Escape empties the search', `${FIELD} === '' || document.querySelector('#demo textarea').hidden || !document.activeElement.ariaLabel?.startsWith('Search')`)
  if (!await ask(`document.querySelector('#demo').contains(document.activeElement)`)) throw Error('Escape led out although the search was open')

  // Closed while it starts, and started again at once, so that the second one overtakes the first. A demo that is left over cannot be
  // seen, but it takes the letters away.
  await ask(`document.querySelector('.end').click()`)
  await ask(`(async () => {
    const quick = WebAssembly.instantiate
    WebAssembly.instantiate = async (...all) => { WebAssembly.instantiate = quick; await new Promise(go => setTimeout(go, 400)); return quick(...all) }
    const gone = new Promise(go => new MutationObserver((_, me) => { me.disconnect(); document.querySelector('.end').click(); go() }).observe(document.querySelector('#demo'), { attributes: true, attributeFilter: ['hidden'] }))
    document.querySelector('.try').click()
    await gone
    if (!document.querySelector('#demo').hidden) throw Error('not closed')
    document.querySelector('.try').click()
  })()`)
  await starts({ ask, until })
  await sleep(700)
  same('so many demos are there', await ask(`document.querySelectorAll('#demo canvas').length`), 1)
  await key('k', 75, 2)
  await until('the search after a start that was broken off', `document.activeElement.ariaLabel?.startsWith('Search')`)
  await letter('o'); await letter('k')
  await until('letters after a start that was broken off', `${FIELD} === 'ok'`)
}

const READS = `[...document.querySelectorAll('.talk .a')].filter(x => x.checkVisibility()).length + ' answers, ' + ([...document.querySelectorAll('.groups li')].filter(x => x.checkVisibility()).length > 40 ? 'the list' : 'no list') + ', ' + [...document.querySelectorAll('.sack .fill')].filter(x => x.clientHeight > 20).length + ' bags'`
const ALL = '5 answers, the list, 3 bags'

/** The page itself, without the demo. */
async function words({ ask, until }) {
  const press = name => ask(`[...document.querySelectorAll('button')].find(x => x.textContent.endsWith(${JSON.stringify(name)})).click()`)
  await until('the page moves', `document.querySelectorAll('.chips button').length === 5`)
  await press('Light')
  same('the theme in the picture', await ask(`document.querySelector('#shot').getAttribute('src') + ' ' + document.querySelector('.pick [aria-pressed=true]').textContent`), 'screenshots/light.png Light')
  await ask(`document.querySelector('.talk').scrollIntoView()`)
  await until('the first answer by itself', `document.querySelectorAll('.talk .a:not(.types)').length === 1`)
  await press('Why in Blood?')
  await until('the next answer, with its link', `document.querySelectorAll('.talk .a:not(.types)').length === 2 && !!document.querySelector('.talk a[href]')`)
  await press('Real WhatsApp')
  same('the list of the other bag', await ask(`document.querySelector('.say').textContent.slice(0, 29) + [...document.querySelectorAll('.groups li')].every(x => x.className === x.dataset.s[3])`), 'Works with our own test serve' + true)
  await until('the bags fill', `(document.querySelector('.rail').scrollIntoView(), !document.querySelector('.rail').classList.contains('wait'))`)
}

/** No JavaScript at all. */
async function withoutScript({ ask }) { same('what one can read', await ask(READS), ALL) }

/** The programs are not there. */
async function without({ ask, until }) {
  same('what one can read', await ask(READS), ALL)
  await until('the page says so', `document.querySelector('.try').textContent.startsWith('That did not work')`)
  if (await ask(`document.querySelector('#shot').hidden || !document.querySelector('#demo').hidden`)) throw Error('the picture is gone')
}

async function phone({ ask, until, tap, drag, write, key, place, shot }) {
  await starts({ ask, until })
  await until('the list of chats', shows('Night Owls'))
  const top = await ask('scrollY')
  await drag(250, 500, 150); await drag(250, 500, 150); await drag(250, 500, 150); await drag(250, 500, 150)
  await until('the page goes on where the list ends', `scrollY > ${top + 50}`)
  await ask(TOP)
  for (let i = 0; i < 4; i++) await drag(250, 200, 550)
  await ask(TOP)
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
  // As a screen reader does it.
  await ask(`[...document.querySelectorAll('#demo [role=button]')].find(x => x.ariaLabel === 'Back').click()`)
  await until('the list again', shows('All filters and lists'))
  await tap(...await place('Settings'))
  await until('the settings', shows('Enter key'))
  await sleep(400)
  await shot('phone-settings')
}

let code = 0
try {
  await Promise.all([page(1100, 800, false, computer), page(390, 760, true, phone), page(800, 600, false, without), page(1000, 700, false, words), page(1000, 700, false, withoutScript)])
  if (wrong.length) throw Error(`the page complained: ${wrong.join('; ')}`)
  console.log('OK: the page and the demo in it run, on a computer and on a phone, next: look at the pictures')
} catch (x) {
  console.log(`NOT OK: ${x.message}${wrong.length ? `\n${wrong.slice(0, 3).join('\n')}` : ''}, fix: run it with a folder and look at the pictures`)
  code = 1
}
browser.kill(); server.close()
await new Promise(go => { browser.on('exit', go); setTimeout(go, 3000) })
rmSync(home, { recursive: true, force: true, maxRetries: 5 })
process.exit(code)
