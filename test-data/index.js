const byId = id => document.getElementById(id)
const editor = byId('message')
const preview = byId('preview')
editor.addEventListener('input', event => {
  const focus = editor.matches(':focus-visible') ? ' · Focus visible' : ''
  byId('edit-result').textContent = (event.inputType || 'Edit') + ' · ' + editor.textContent.length + ' characters' + focus
}, {capture: true})

function showLocale() {
  const locale = byId('intl-locale').value
  const timeZone = byId('intl-zone').value
  const clock = new Intl.DateTimeFormat(locale, {dateStyle: 'long', timeStyle: 'short', timeZone})
  const price = new Intl.NumberFormat(locale, {style: 'currency', currency: 'EUR'})
  const sorter = new Intl.Collator(locale, {numeric: true, sensitivity: 'base'})
  const files = ['Item 10', 'item 2', 'Item 1'].sort(sorter.compare)
  const list = new Intl.ListFormat(locale)
  const relative = new Intl.RelativeTimeFormat(locale, {numeric: 'auto'})
  const language = new Intl.Locale(Intl.getCanonicalLocales(locale)[0])
  byId('intl-result').textContent = [
    clock.format(Date.parse('2025-12-31T15:30:00Z')), price.format(1234.5), list.format(files),
    relative.format(-1, 'day'), language.baseName
  ].join(' · ')
}
byId('intl-locale').onchange = showLocale
byId('intl-zone').onchange = showLocale
showLocale()

byId('dom-update').onclick = () => {
  const output = byId('dom-result')
  const old = output.firstChild.nextSibling
  const end = old.nextSibling
  const next = document.createElement('span')
  output.dataset.updateCount++
  output.classList.toggle('highlight', output.dataset.updateCount % 2 === 1)
  const style = output.classList.contains('highlight') ? 'highlighted' : 'plain'
  next.appendChild(document.createTextNode('Update ' + output.dataset.updateCount + ' · ' + style +
    ' · Stylesheets ' + document.styleSheets.length))
  output.removeChild(old)
  output.insertBefore(next, end)
}

byId('diagnose').onclick = () => {
  byId('warning-result').textContent = 'Check snapshot warnings for missingDemoMethod.'
  Promise.resolve().then(() => document.missingDemoMethod())
}

byId('composer').onsubmit = event => {
  event.preventDefault()
  const author = byId('name').value || 'Anonymous'
  const notify = byId('notify').checked ? 'on' : 'off'
  preview.textContent = author + ' (' + byId('country').value + ') · ' +
    byId('topic').value + ' · Notifications ' + notify + '\n' + editor.innerText
}
editor.onkeydown = event => {
  if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
    event.preventDefault()
    byId('composer').requestSubmit()
  } else if (event.key === 'Escape') {
    editor.textContent = ''
    preview.textContent = 'Message cleared'
  }
}

byId('load').onclick = () => {
  byId('load').disabled = true
  byId('result').textContent = 'Loading…'
  setTimeout(() => {
    byId('result').innerHTML = '<p id="ready">Content ready</p>'
    byId('load').disabled = false
  }, 500)
}

byId('identity').textContent = [
  navigator.userAgent, navigator.platform, navigator.language,
  'Languages ' + navigator.languages.join(', '),
  'Number format ' + (12345.67).toLocaleString(),
  'Cookies ' + (navigator.cookieEnabled ? 'enabled' : 'disabled'),
  navigator.onLine ? 'Online' : 'Offline'
].join(' · ')

byId('display').textContent = [
  'Screen ' + screen.width + '×' + screen.height,
  'Viewport ' + innerWidth + '×' + innerHeight,
  'Pixel ratio ' + devicePixelRatio,
  screen.colorDepth + '-bit color'
].join(' · ')

const narrow = matchMedia('(max-width: 600px)').matches
const portrait = matchMedia('(orientation: portrait)').matches
byId('media').textContent = 'Media queries · ' + (narrow ? '600px or narrower' : 'Wider than 600px') +
  ' · ' + (portrait ? 'Portrait' : 'Landscape')

byId('build-url').onclick = () => {
  const target = new URL('/', location.href)
  target.searchParams.set('q', byId('query').value)
  target.searchParams.append('tag', 'go')
  target.searchParams.append('tag', 'browser')
  const link = byId('generated-link')
  link.href = target.href
  link.textContent = target.href
}

const params = new URLSearchParams(location.search)
if (params.has('q')) {
  byId('query').value = params.get('q')
  byId('decoded').textContent = 'Search term “' + params.get('q') + '” · Tags ' + params.getAll('tag').join(', ')
}

function showRoute() {
  const view = history.state?.view || 'home'
  byId('route').textContent = view + ' · ' + location.pathname + location.search + ' · Entries ' + history.length
  const state = history.state
  if (state?.self === state && state?.tags instanceof Map) {
    byId('route').textContent += ' · Cloned tags ' + Array.from(state.tags.get(view)).join(', ')
  }
}
byId('clone').onclick = () => {
  const draft = {view: 'draft', tags: new Map([['draft', new Set(['go', 'web'])]])}
  draft.self = draft
  const copy = structuredClone(draft)
  draft.tags.clear()
  history.pushState(copy, '', '?view=draft')
  copy.tags.clear()
  showRoute()
}
byId('push-state').onclick = () => {
  history.pushState({view: 'inbox'}, '', '?view=inbox')
  showRoute()
}
byId('replace-state').onclick = () => {
  history.replaceState({view: 'drafts'}, '', '?view=drafts')
  showRoute()
}
byId('history-back').onclick = () => history.back()
byId('history-forward').onclick = () => history.forward()
window.addEventListener('popstate', showRoute)
showRoute()

const noteForm = byId('note-form')
const formResult = byId('form-result')
byId('inspect-data').onclick = () => {
  formResult.textContent = Array.from(new FormData(noteForm), ([k, v]) => k + '=' + v).join(', ')
}
noteForm.onsubmit = async event => {
  event.preventDefault()
  const data = new FormData(noteForm)
  data.append('attachment', new Blob([data.get('note')], {type: 'text/plain'}), 'note.txt')
  try {
    const response = await fetch(noteForm.action, {method: 'POST', body: data})
    formResult.textContent = response.ok ? await response.text() : 'Upload failed · HTTP ' + response.status
  } catch {
    formResult.textContent = 'Upload failed. Check POST permission.'
  }
}

byId('files').onchange = event => {
  const names = Array.from(event.target.files, f => f.name + ' (' + f.type + ', ' + f.size + ' bytes)')
  byId('selection').textContent = names.join(', ') || 'No files selected'
}

const items = byId('items')
const posts = [
  ['Mina Park', 'Took the long way to the bakery this morning. Found a tiny bookshop in an old train station and came home with a field guide to birds.'],
  ['Leo Costa', 'Last light over the hills. I tried drawing the view from my kitchen window with just a few shapes.'],
  ['Sam Rivera', 'The neighborhood tool library is open on Saturdays again. I borrowed a drill, fixed a shelf and met two people on my street.'],
  ['June Ellis', 'A pair of swifts moved into the eaves this week. They fly past my desk every few minutes.'],
  ['Theo Kim', 'Finally got the first roll of film from my old camera developed. The best shot was the one I took by accident.'],
  ['Ari Patel', 'The tomatoes have taken over the balcony. If you live near the park, bring a basket.'],
  ['Noa Martin', 'Found the missing piece of our puzzle in the piano bench. Nobody here plays the piano.'],
  ['Kai West', 'We planted a row of sunflowers by the bus stop last spring. The tallest one is just above the shelter now.'],
  ['Aya Chen', 'The new footbridge opened this morning. I can finally bike to the lake without crossing the highway.']
]
function appendPost(label) {
  const index = items.children.length % posts.length
  const [name, text] = posts[index]
  const item = document.createElement('li')
  item.className = 'flex gap-3'
  const color = ['bg-blue-100 text-blue-800', 'bg-orange-100 text-orange-800', 'bg-teal-100 text-teal-800'][index % 3]
  item.innerHTML = '<span class="avatar grid size-10 shrink-0 place-items-center rounded-full font-semibold ' +
    color + '" aria-hidden="true"></span><div><strong class="text-[15px]"></strong><small class="ml-2 text-[13px] text-slate-500"></small><p></p></div>'
  item.querySelector('.avatar').textContent = name.split(' ').map(part => part[0]).join('')
  item.querySelector('strong').textContent = name
  item.querySelector('small').textContent = label
  const body = item.querySelector('p')
  body.textContent = text
  if (index === 1) body.className = 'sunset'
  items.appendChild(item)
}
for (let i = 1; i <= 3; i++) appendPost('Feed item ' + i)

let lastY = 0
function feedBottom() {
  return items.scrollHeight - items.clientHeight
}
function atFeedBottom() {
  if (items.scrollTop >= feedBottom()) return true
  // At fractional zoom the rounded heights can exceed the actual scroll range.
  const last = items.lastElementChild
  return items.clientHeight > 0 && last && last.getBoundingClientRect().bottom <= items.getBoundingClientRect().bottom + 1
}
function showPosition() {
  byId('feed-position').textContent = Math.round(items.scrollTop) + ' / ' + feedBottom() + ' px'
}
showPosition()
if (window.ResizeObserver) new ResizeObserver(showPosition).observe(items)

function loadItem(showNewest = false) {
  if (byId('xhr').disabled) return
  byId('xhr').disabled = true
  const request = new XMLHttpRequest()
  request.open('GET', '/feed?page=' + (items.children.length + 1))
  request.responseType = 'json'
  request.onload = () => {
    const status = byId('feed-status')
    if (request.status === 204 || (request.status === 200 && !request.response?.item)) {
      status.textContent = 'No new posts'
      return
    }
    status.textContent = 'HTTP ' + request.status
    if (request.status !== 200) return
    appendPost(request.response.item)
    status.textContent += ' · ' + items.children.length + ' items'
    if (showNewest) {
      // Leave part of the post's bottom padding for the next scroll.
      items.scrollTop = Math.max(0, feedBottom() - 16)
      lastY = items.scrollTop
    }
    showPosition()
  }
  request.onerror = () => { byId('feed-status').textContent = 'Request failed' }
  request.onloadend = () => { byId('xhr').disabled = false }
  request.send()
}
byId('xhr').onclick = () => loadItem(true)
items.addEventListener('scroll', () => {
  if (items.scrollTop > lastY && atFeedBottom()) loadItem()
  lastY = items.scrollTop
  showPosition()
})

byId('clock').onclick = () => {
  byId('clock').disabled = true
  const start = performance.now()
  let count = 0
  byId('ticks').textContent = 'Waiting for frame'
  queueMicrotask(() => { byId('ticks').textContent = 'Microtask' })
  requestAnimationFrame(time => {
    byId('ticks').textContent += ' · Frame at ' + Math.round(time - start) + ' ms'
  })
  const timer = setInterval(() => {
    byId('ticks').textContent += ' · Tick ' + ++count
    if (count === 3) {
      clearInterval(timer)
      byId('clock').disabled = false
    }
  }, 250)
}

byId('parallel').onclick = async () => {
  byId('parallel').disabled = true
  const status = byId('network')
  status.textContent = 'Loading three items…'
  const controller = new AbortController()
  const xhr = new XMLHttpRequest()
  const item = page => fetch('/feed?delay=1&page=' + page, {signal: controller.signal})
    .then(response => response.json()).then(data => data.item)
  const middle = new Promise((resolve, reject) => {
    xhr.open('GET', '/feed?delay=1&page=2')
    xhr.responseType = 'json'
    xhr.onload = () => resolve(xhr.response.item)
    xhr.onerror = xhr.onabort = () => reject(new Error('XHR stopped'))
    xhr.send()
  })
  byId('abort').onclick = () => {
    controller.abort()
    xhr.abort()
  }
  try {
    const items = await Promise.all([item(1), middle, item(3)])
    status.innerHTML = '<span id="batch-ready"></span>'
    byId('batch-ready').textContent = items.join(' · ')
  } catch {
    status.textContent = controller.signal.aborted ? 'Requests cancelled' : 'Request failed'
  } finally {
    byId('parallel').disabled = false
    byId('abort').onclick = null
  }
}

byId('load-package').onclick = async () => {
  const result = byId('package-result')
  try {
    const response = await fetch('https://cdn.jsdelivr.net/npm/dayjs@1.11.13/package.json')
    const info = await response.json()
    result.textContent = response.type + ' · ' + info.name + ' ' + info.version
  } catch {
    result.textContent = 'Package request blocked or unavailable'
  }
}

byId('load-cdn').onclick = () => {
  const result = byId('cdn-result')
  const script = document.createElement('script')
  script.src = 'https://cdn.jsdelivr.net/npm/dayjs@1.11.13/dayjs.min.js'
  script.integrity = 'sha384-DpVxUeeBWjUvUV1czyIHJAjh+jYUZFu2lLakbdua5vbwOrBGi1UgaKCHjTC+x3Ky'
  script.crossOrigin = 'anonymous'
  script.onload = () => {
    result.textContent = 'Day.js · ' + dayjs('2024-02-28').add(1, 'day').format('MMMM D, YYYY')
  }
  script.onerror = () => { result.textContent = 'Day.js unavailable. Check scriptOrigins and connectivity.' }
  result.textContent = 'Loading Day.js…'
  document.head.appendChild(script)
}

byId('ws-send').onclick = () => {
  const result = byId('ws-result')
  const message = byId('ws-message').value
  byId('ws-send').disabled = true
  result.textContent = 'Connecting…'
  const socket = new WebSocket('/socket')
  socket.onopen = () => socket.send(message)
  socket.onmessage = event => {
    result.innerHTML = '<span id="ws-echo"></span>'
    byId('ws-echo').textContent = 'Echo · ' + event.data
    socket.close(1000, 'done')
  }
  socket.onerror = () => { result.textContent = 'WebSocket connection failed' }
  socket.onclose = event => {
    byId('ws-send').disabled = false
    const status = document.createElement('span')
    status.id = 'ws-closed'
    status.textContent = ' · Closed ' + event.code
    result.appendChild(status)
  }
}

const views = document.querySelectorAll('#views button')
for (const button of views) {
  button.onclick = () => {
    for (const view of views) {
      const selected = view === button
      view.setAttribute('aria-pressed', String(selected))
      byId(view.getAttribute('aria-controls')).hidden = !selected
    }
    if (byId('realtime').hidden) stopStream()
    if (!byId('feed-view').hidden) showPosition()
  }
}

const conversation = byId('conversation')
const transport = byId('transport')
const promptField = byId('stream-prompt')
const streamStatus = byId('stream-status')
const streamLog = byId('stream-log')
let stream

transport.onchange = () => {
  byId('stream-url').textContent = transport.value === 'fetch' ? 'GET /reply' : 'GET /events'
}

byId('codec-run').onclick = async () => {
  const output = byId('codec-result')
  const input = byId('codec-input').value
  let text = '', size = 0
  const source = new ReadableStream({
    start(controller) {
      for (let i = 0; i < input.length; i++) controller.enqueue(input[i])
      controller.close()
    }
  })
  await source.pipeThrough(new TextEncoderStream())
    .pipeThrough(new TransformStream({
      transform(bytes, controller) {
        size += bytes.length
        for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
      }
    }))
    .pipeThrough(new TextDecoderStream())
    .pipeTo(new WritableStream({write(chunk) { text += chunk }}))
  output.textContent = text + ' · ' + size + ' bytes · ' + (text === input ? 'Match' : 'Mismatch')
}

async function* replyChunks(body) {
  const decoder = new TextDecoder()
  for await (const bytes of body) {
    const text = decoder.decode(bytes, {stream: true})
    if (text) yield text
  }
  const rest = decoder.decode()
  if (rest) yield rest
}

async function fetchReply(topic, append, done) {
  const controller = new AbortController()
  const signal = controller.signal
  stream = {close: () => controller.abort()}
  try {
    const response = await fetch('/reply?topic=' + topic, {signal})
    if (!response.ok) throw new Error('Request failed')
    streamStatus.textContent = 'Streaming'
    const encoder = new TextEncoder()
    let count = 0, size = 0
    for await (const text of replyChunks(response.body)) {
      if (signal.aborted) return
      size += encoder.encode(text).length
      append(text, ++count, size + ' bytes')
    }
    if (!signal.aborted) done()
  } catch {
    if (!signal.aborted) stopStream('Stream failed')
  }
}

function stopStream(reason = 'Stopped') {
  if (!stream) return
  stream.close()
  stream = null
  transport.disabled = false
  streamStatus.textContent = reason
  const answer = byId('stream-answer')
  if (answer) answer.className = ''
  byId('stream-send').hidden = false
  byId('stream-stop').hidden = true
}
byId('stream-stop').onclick = () => stopStream()

for (const sample of document.querySelectorAll('#samples button')) {
  sample.onclick = () => {
    promptField.value = sample.textContent
    byId('prompt-form').requestSubmit()
  }
}

byId('prompt-form').onsubmit = event => {
  event.preventDefault()
  const prompt = promptField.value.trim()
  if (!prompt || stream) return
  promptField.value = ''
  byId('welcome').hidden = true
  byId('stream-send').hidden = true
  byId('stream-stop').hidden = false
  transport.disabled = true
  byId('stream-hint').hidden = true
  byId('stream-count').textContent = transport.value === 'fetch' ? '0 bytes' : '0 messages'
  streamLog.textContent = ''
  streamStatus.textContent = 'Connecting…'
  byId('stream-answer')?.removeAttribute('id')

  const question = document.createElement('p')
  question.className = 'ml-auto mb-6 w-fit max-w-[85%] rounded-2xl rounded-br-sm bg-blue-50 px-4 py-2.5 whitespace-pre-wrap'
  question.textContent = prompt
  conversation.appendChild(question)
  const author = document.createElement('strong')
  author.className = 'text-blue-600'
  author.textContent = 'Domwisp'
  conversation.appendChild(author)
  const answer = document.createElement('p')
  conversation.appendChild(answer)
  conversation.scrollTop = conversation.scrollHeight

  const topic = /haiku|poem/i.test(prompt) ? 'haiku' : /joke/i.test(prompt) ? 'joke' : 'events'
  function append(text, number, progress) {
    if (!answer.id) {
      answer.id = 'stream-answer'
      answer.className = 'streaming'
    }
    answer.textContent += text
    conversation.scrollTop = conversation.scrollHeight
    byId('stream-count').textContent = progress
    const row = document.createElement('li')
    row.className = 'flex gap-3 py-2.5 wrap-anywhere'
    row.innerHTML = '<span class="min-w-[3ch] text-slate-500"></span><code></code>'
    row.querySelector('span').textContent = '#' + number
    row.querySelector('code').textContent = JSON.stringify(text)
    streamLog.prepend(row)
    if (streamLog.children.length > 10) streamLog.children[10].remove()
  }
  function done() {
    stopStream()
    streamStatus.innerHTML = '<span id="stream-done">Complete</span>'
  }
  if (transport.value === 'fetch') {
    fetchReply(topic, append, done)
    return
  }
  stream = new EventSource('/events?topic=' + topic)
  stream.onopen = () => { streamStatus.textContent = 'Streaming' }
  stream.onmessage = event => {
    const number = event.lastEventId
    append(JSON.parse(event.data), number, number + (number === '1' ? ' message' : ' messages'))
  }
  stream.addEventListener('done', done)
  stream.onerror = () => {
    if (stream.readyState === EventSource.CLOSED) stopStream('Stream failed')
    else streamStatus.textContent = 'Reconnecting…'
  }
}

byId('run-checks').onclick = async () => {
  const results = byId('check-result')
  const report = value => { results.textContent += ' · ' + value }
  results.textContent = (window.top === window ? 'Top page' : 'Frame') + ' ' + document.visibilityState
  const sample = byId('check-sample')
  sample.replaceChildren()
  const measure = new PerformanceObserver((entries, observer) => {
    for (const entry of entries.getEntriesByName('checks')) {
      report(entry.duration.toFixed(1) + ' ms')
      observer.disconnect()
    }
  })
  measure.observe({entryTypes: ['measure']})
  performance.mark('begin-checks')
  const detached = document.implementation.createHTMLDocument('Preview')
  detached.body.innerHTML = '<div></div>'
  const box = document.importNode(detached.body.firstElementChild, true)
  sample.insertAdjacentElement('beforeend', box)
  report(detached.title + ' imported')
  const changes = new MutationObserver((records, observer) => {
    observer.disconnect()
    report(records.length + ' mutations')
  })
  changes.observe(box, {attributes: true, childList: true})
  const size = new ResizeObserver(([entry], observer) => {
    observer.disconnect()
    report('Width ' + entry.contentRect.width + 'px')
  })
  size.observe(box)
  const visible = new IntersectionObserver(([entry], observer) => {
    observer.disconnect()
    report(entry.isIntersecting ? 'In viewport' : 'Outside viewport')
  })
  visible.observe(box)
  box.style.width = '96px'
  box.style.display = 'block'
  box.toggleAttribute('data-ready', true)
  report(box.getAttributeNode('data-ready').name + ' ' + getComputedStyle(box).display)

  const preview = detached.createRange()
  preview.selectNode(detached.body)
  const fragment = preview.createContextualFragment('<span>Ready</span><span> to chat</span>')
  const walker = detached.createTreeWalker(fragment, NodeFilter.SHOW_ELEMENT)
  const serializer = new XMLSerializer()
  const template = document.createElement('template')
  let markup = ''
  for (let part = walker.firstChild(); part; part = walker.nextSibling()) {
    markup += serializer.serializeToString(part)
  }
  template.innerHTML = markup
  box.append(template.content.cloneNode(true))
  report('Template ' + box.textContent)
  const text = document.createNodeIterator(box, NodeFilter.SHOW_TEXT).nextNode()
  const range = document.createRange()
  range.selectNodeContents(text)
  const selected = getSelection()
  selected.removeAllRanges()
  selected.addRange(range)
  report('Selected ' + selected.toString())
  selected.removeAllRanges()
  const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  icon.setAttribute('width', '12')
  icon.setAttribute('height', '12')
  const dot = document.createElementNS(icon.namespaceURI, 'circle')
  dot.setAttributeNS(null, 'r', '5')
  dot.setAttribute('cx', '6')
  dot.setAttribute('cy', '6')
  icon.append(dot)
  box.querySelector(':scope > span').after(icon)
  const badge = document.createElement('span')
  box.append(badge)
  const shadow = badge.attachShadow({mode: 'open'})
  const sheet = new CSSStyleSheet()
  sheet.replaceSync('span {color: green}')
  shadow.adoptedStyleSheets = [sheet]
  shadow.innerHTML = '<span>OK</span>'
  if (text.compareDocumentPosition(icon) & Node.DOCUMENT_POSITION_FOLLOWING) {
    report('SVG ' + icon.localName + ' · shadow ' + shadow.textContent)
  }

  const log = document.createElement('div')
  log.style.cssText = 'height: 24px; overflow-y: auto'
  log.innerHTML = '<div style="height:24px">First item</div><div style="height:24px">Last item</div>'
  sample.appendChild(log)
  log.lastElementChild.scrollIntoView({block: 'end', container: 'nearest'})
  report('Scrolled ' + log.scrollTop + 'px')

  const link = document.createElement('link')
  link.rel = 'stylesheet'
  link.href = '/index.css'
  link.onload = () => { report('Stylesheet loaded'); link.remove() }
  link.onerror = () => { report('Stylesheet failed'); link.remove() }
  document.head.appendChild(link)

  const channel = new MessageChannel()
  channel.port1.onmessage = event => {
    report('Message ' + atob(event.data))
    channel.port1.close()
    channel.port2.close()
    performance.measure('checks', 'begin-checks')
    performance.clearMarks('begin-checks')
    performance.clearMeasures('checks')
  }
  const id = crypto.randomUUID()
  const headers = new Headers({'X-Check': id})
  const request = new Request(location.href, {headers})
  const reply = Response.json({id: request.headers.get('x-check')})
  if ((await reply.clone().json()).id === id && (await reply.json()).id === id) {
    report('UUID round trip · ' + crypto.getRandomValues(new Uint8Array(8)).length + ' random bytes')
  }
  const reason = AbortSignal.abort().reason
  if (reason instanceof DOMException) report(reason.name)
  channel.port2.postMessage(btoa('delivered'))
}

byId('run-runtime').onclick = () => {
  const parser = new DOMParser()
  const state = parser.parseFromString('<state>Ready</state>', 'application/xml').documentElement.textContent
  const message = parser.parseFromString('<p>Parsed HTML</p>', 'text/html').body.textContent
  const result = byId('runtime-result')
  const badge = document.createElement('dw-state')
  result.replaceChildren(badge)
  if (!customElements.get('dw-state')) {
    customElements.define('dw-state', class extends HTMLElement {
      static get observedAttributes() { return ['label'] }
      connectedCallback() { this.textContent = 'Connected' }
      attributeChangedCallback(name, old, value) { this.textContent += ' · ' + value }
    })
  }
  badge.setAttribute('label', state)
  const log = text => badge.append(' · ' + text)
  customElements.whenDefined('dw-state').then(() => log(message))
  const problem = new Error('Demo')
  const caught = event => {
    if (event.error !== problem) return
    event.preventDefault()
    window.removeEventListener('error', caught)
    log('Microtask error caught')
  }
  window.addEventListener('error', caught)
  queueMicrotask(() => { throw problem })
  const rejected = Promise.reject(problem)
  const onReject = event => {
    if (event.promise !== rejected) return
    event.preventDefault()
    window.removeEventListener('unhandledrejection', onReject)
    rejected.catch(() => log('Rejection caught'))
  }
  const handled = event => {
    if (event.promise !== rejected) return
    window.removeEventListener('rejectionhandled', handled)
    log('Handled')
  }
  window.addEventListener('unhandledrejection', onReject)
  window.addEventListener('rejectionhandled', handled)
  let first
  requestAnimationFrame(time => { first = time })
  requestAnimationFrame(time => log(first === time ? 'Shared frame' : 'Separate frames'))
  const animation = badge.animate([{opacity: 0.4}, {opacity: 1}], 120)
  animation.finished.then(() => log('Animation finished'))
}

let scriptRun = 0
byId('run-scripts').onclick = () => {
  const output = byId('script-result')
  output.textContent = 'Loading…'
  scriptRun++
  for (const file of ['first', 'second']) {
    const script = document.createElement('script')
    script.async = false
    script.dataset.run = scriptRun
    script.src = '/modules/' + file + '.js'
    script.onload = () => script.remove()
    script.onerror = () => { output.textContent = 'Script failed'; script.remove() }
    document.head.appendChild(script)
  }
}

function showDrafts(action) {
  const output = byId('db-result')
  const open = indexedDB.open('playground', 1)
  open.onupgradeneeded = () => open.result.createObjectStore('drafts', {autoIncrement: true})
  open.onerror = () => { output.textContent = open.error.name }
  open.onsuccess = () => {
    const db = open.result
    const tx = db.transaction('drafts', action === 'read' ? 'readonly' : 'readwrite')
    const drafts = tx.objectStore('drafts')
    if (action === 'add') drafts.add({title:'Untitled', tags:new Set(['draft'])})
    if (action === 'clear') drafts.clear()
    const read = drafts.getAll()
    tx.oncomplete = () => {
      const rows = read.result
      const last = rows[rows.length - 1]
      output.textContent = last ? rows.length + ' saved · ' + last.title + ' · ' + [...last.tags].join(', ') : 'No drafts'
      db.close()
    }
    tx.onabort = () => { output.textContent = tx.error.name; db.close() }
  }
}
for (const op of ['add', 'read', 'clear']) byId('db-' + op).onclick = () => showDrafts(op)
