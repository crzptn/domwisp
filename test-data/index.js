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

let pageNumber = 0
function loadItem() {
  if (byId('xhr').disabled) return
  byId('xhr').disabled = true
  const request = new XMLHttpRequest()
  request.open('GET', '/feed?page=' + (pageNumber + 1))
  request.responseType = 'json'
  request.onload = () => {
    byId('feed-status').textContent = 'HTTP ' + request.status + ' · Scroll Y ' + window.scrollY
    if (request.status !== 200) return
    const item = document.createElement('li')
    item.textContent = request.response.item
    byId('items').appendChild(item)
    pageNumber++
  }
  request.onerror = () => { byId('feed-status').textContent = 'Request failed' }
  request.onloadend = () => { byId('xhr').disabled = false }
  request.send()
}
byId('xhr').onclick = loadItem
let lastY = 0
window.addEventListener('scroll', () => {
  if (window.scrollY > lastY) loadItem()
  lastY = window.scrollY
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
