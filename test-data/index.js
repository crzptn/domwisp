const byId = id => document.getElementById(id)
const editor = byId('message')
const preview = byId('preview')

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
  'Cookies ' + (navigator.cookieEnabled ? 'enabled' : 'disabled')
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
  return last && last.getBoundingClientRect().bottom <= items.getBoundingClientRect().bottom + 1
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
const promptField = byId('stream-prompt')
const streamStatus = byId('stream-status')
const streamLog = byId('stream-log')
let stream

function stopStream(reason = 'Stopped') {
  if (!stream) return
  stream.close()
  stream = null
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
  byId('stream-hint').hidden = true
  byId('stream-count').textContent = '0 messages'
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
  stream = new EventSource('/events?topic=' + topic)
  stream.onopen = () => { streamStatus.textContent = 'Streaming' }
  stream.onmessage = event => {
    if (!answer.id) {
      answer.id = 'stream-answer'
      answer.className = 'streaming'
    }
    answer.textContent += JSON.parse(event.data)
    conversation.scrollTop = conversation.scrollHeight
    byId('stream-count').textContent = event.lastEventId + (event.lastEventId === '1' ? ' message' : ' messages')
    const row = document.createElement('li')
    row.className = 'flex gap-3 py-2.5 wrap-anywhere'
    row.innerHTML = '<span class="min-w-[3ch] text-slate-500"></span><code></code>'
    row.querySelector('span').textContent = '#' + event.lastEventId
    row.querySelector('code').textContent = event.data
    streamLog.prepend(row)
    if (streamLog.children.length > 10) streamLog.children[10].remove()
  }
  stream.addEventListener('done', () => {
    stopStream()
    streamStatus.innerHTML = '<span id="stream-done">Complete</span>'
  })
  stream.onerror = () => {
    if (stream.readyState === EventSource.CLOSED) stopStream('Stream failed')
    else streamStatus.textContent = 'Reconnecting…'
  }
}
