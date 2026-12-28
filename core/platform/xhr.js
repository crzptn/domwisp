const requests = new WeakMap()

class ProgressEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.loaded = init.loaded || 0
    this.total = init.total || 0
    this.lengthComputable = !!init.lengthComputable
  }
}

function xhrState(xhr, state) {
  xhr.readyState = state
  xhr.dispatchEvent(new Event('readystatechange'))
}

function resetResponse(xhr) {
  xhr.status = 0
  xhr.statusText = xhr.responseURL = xhr.responseText = ''
  xhr.response = null
  xhr.responseXML = null
}

function finishUpload(xhr, req, type, size = 0) {
  if (!req.uploading) return
  req.uploading = false
  const progress = {loaded: size, total: size, lengthComputable: type === 'load'}
  if (type === 'load') xhr.upload.dispatchEvent(new ProgressEvent('progress', progress))
  xhr.upload.dispatchEvent(new ProgressEvent(type, progress))
  xhr.upload.dispatchEvent(new ProgressEvent('loadend', progress))
}

function xhrFailure(xhr, req, reason) {
  req.sending = false
  req.headers = Object.create(null)
  resetResponse(xhr)
  xhrState(xhr, 4)
  finishUpload(xhr, req, reason)
  xhr.dispatchEvent(new ProgressEvent(reason))
  xhr.dispatchEvent(new ProgressEvent('loadend'))
}

function sendXHR(xhr, req, payload) {
  if (requests.get(xhr) !== req || !req.sending) return
  const binary = xhr.responseType === 'arraybuffer' || xhr.responseType === 'blob'
  const args = [req.url, req.method, req.headers, payload, xhr.timeout, binary]
  if (!req.async) return receiveXHR(xhr, req, host.fetch(...args))
  req.id = host.fetchAsync(...args, result => receiveXHR(xhr, req, result))
  if (!req.id) tasks.push(() => receiveXHR(xhr, req, null))
}

function receiveXHR(xhr, req, result) {
  const active = () => requests.get(xhr) === req && req.sending
  if (!active()) return
  req.id = 0
  if (!result || result.timeout) {
    xhrFailure(xhr, req, result?.timeout ? 'timeout' : 'error')
    if (!req.async) throw new Error('NetworkError')
    return
  }
  finishUpload(xhr, req, 'load', result.sent)
  if (!active()) return
  xhr.status = result.status
  xhr.statusText = result.statusText
  xhr.responseURL = result.url
  req.headers = result.headers
  xhrState(xhr, 2)
  if (!active()) return
  if (!xhr.responseType || xhr.responseType === 'text') xhr.responseText = xhr.response = result.body
  xhrState(xhr, 3)
  if (!active()) return
  const progress = {loaded: result.size, total: result.size, lengthComputable: true}
  xhr.dispatchEvent(new ProgressEvent('progress', progress))
  if (!active()) return
  if (xhr.responseType === 'json') {
    try { xhr.response = JSON.parse(result.body) } catch { xhr.response = null }
  } else if (xhr.responseType === 'arraybuffer') xhr.response = result.body
  else if (xhr.responseType === 'blob') {
    xhr.response = new Blob([result.body], {type: req.mime || result.headers['content-type']})
  }
  req.sending = false
  xhrState(xhr, 4)
  xhr.dispatchEvent(new ProgressEvent('load', progress))
  xhr.dispatchEvent(new ProgressEvent('loadend', progress))
}

class XMLHttpRequest extends EventTarget {
  constructor() {
    super()
    this.readyState = 0
    this.responseType = ''
    this.timeout = 0
    this.withCredentials = false
    this.upload = new EventTarget()
    resetResponse(this)
  }
  open(method, input, async = true) {
    method = String(method).toUpperCase()
    if (method !== 'GET' && method !== 'POST') throw new TypeError('unsupported request method')
    const url = new URL(input, document.baseURI)
    url.hash = ''
    const previous = requests.get(this)
    if (previous?.id) host.cancelRequest(previous.id)
    requests.set(this, {url: url.href, method, async, sending: false, headers: Object.create(null)})
    resetResponse(this)
    xhrState(this, 1)
  }
  setRequestHeader(name, value) {
    const req = requests.get(this)
    if (this.readyState !== 1 || req.sending) throw new Error('InvalidStateError')
    name = String(name).toLowerCase()
    value = String(value).trim()
    if (!name || /[\s:]/.test(name) || /[\r\n]/.test(value)) throw new TypeError('invalid header')
    req.headers[name] = req.headers[name] ? req.headers[name] + ', ' + value : value
  }
  getResponseHeader(name) {
    if (this.readyState < 2) return null
    return requests.get(this).headers[String(name).toLowerCase()] ?? null
  }
  getAllResponseHeaders() {
    if (this.readyState < 2) return ''
    const headers = requests.get(this).headers
    return Object.keys(headers).sort().map(key => key + ': ' + headers[key] + '\r\n').join('')
  }
  overrideMimeType(type) { requests.get(this).mime = String(type) }
  send(body = null) {
    const req = requests.get(this)
    if (this.readyState !== 1 || req.sending) throw new Error('InvalidStateError')
    const payload = requestBody(req.method === 'GET' ? null : body, req.headers)
    payload.Credentials = this.withCredentials
    req.sending = true
    req.uploading = req.method === 'POST' && body != null
    this.dispatchEvent(new ProgressEvent('loadstart'))
    if (req.uploading) this.upload.dispatchEvent(new ProgressEvent('loadstart'))
    const run = () => sendXHR(this, req, payload)
    if (req.async) tasks.push(run)
    else run()
  }
  abort() {
    const req = requests.get(this)
    if (req?.id) host.cancelRequest(req.id)
    if (req?.sending) xhrFailure(this, req, 'abort')
    if (requests.get(this) === req) this.readyState = 0
  }
}

for (const target of [XMLHttpRequest, XMLHttpRequest.prototype]) {
  Object.assign(target, {UNSENT: 0, OPENED: 1, HEADERS_RECEIVED: 2, LOADING: 3, DONE: 4})
}
