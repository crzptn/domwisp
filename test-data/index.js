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
