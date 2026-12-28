function requestBody(body, headers) {
  if (body instanceof FormData) return {Fields: multipartFields(body)}
  if (body instanceof Blob || body instanceof ArrayBuffer || ArrayBuffer.isView(body)) {
    if (body.type && !headers['content-type']) headers['content-type'] = body.type
    return {Data: asBytes(body).slice()}
  }
  if (!headers['content-type']) {
    headers['content-type'] = body instanceof URLSearchParams
      ? 'application/x-www-form-urlencoded;charset=UTF-8' : 'text/plain'
  }
  return {Text: String(body ?? '')}
}

async function fetch(input, options = {}) {
  if (input instanceof Request) {
    options = new Request(input, options)
    input = options.url
  }
  if (options.credentials && options.credentials !== 'same-origin' && options.credentials !== 'include') {
    throw new TypeError('unsupported credentials mode')
  }
  const headers = Object.create(null)
  for (const [key, value] of new Headers(options.headers)) headers[key] = value
  const payload = requestBody(options.body, headers)
  payload.Credentials = options.credentials === 'include'
  const url = String(input), method = String(options.method || 'GET')
  const signal = options.signal
  const state = signalStates.get(signal)
  if (signal != null && !state) throw new TypeError('expected an AbortSignal')
  if (state?.aborted) throw state.reason
  return new Promise((resolve, reject) => {
    let controller, pulled
    const finish = () => {
      state?.cancel.delete(abort)
      pulled?.()
      pulled = null
    }
    const cancel = () => {
      host.cancelRequest(id)
      finish()
    }
    const abort = reason => {
      cancel()
      if (controller) controller.error(reason)
      else reject(reason)
    }
    const receive = (kind, value) => {
      if (kind === 'error') return abort(new TypeError('request failed'))
      if (kind === 'headers') {
        const body = [204, 205, 304].includes(value.status) ? null : new ReadableStream({
          type: 'bytes',
          start(c) { controller = c },
          pull() {
            return new Promise(ready => {
              pulled = ready
              host.pullFetch(id)
            })
          },
          cancel
        }, {highWaterMark: 1})
        resolve(fetchResponse(value, body, id))
      } else if (kind === 'data') {
        controller.enqueue(new Uint8Array(value))
        pulled()
        pulled = null
      } else {
        finish()
        if (controller) {
          controller.close()
          controller.byobRequest?.respond(0)
        }
      }
    }
    const id = host.startFetch(url, method, headers, payload, receive)
    if (!id) reject(new TypeError('request failed'))
    else state?.cancel.add(abort)
  })
}

const responseRequests = new WeakMap()

class Response {
  constructor(data = null, init = {}) {
    this.status = init.status === undefined ? 200 : Number(init.status)
    if (!Number.isInteger(this.status) || this.status < 200 || this.status > 599) throw new RangeError('invalid status')
    if (data != null && [204, 205, 304].includes(this.status)) throw new TypeError('unexpected body')
    this.statusText = String(init.statusText || '')
    this.headers = new Headers(init.headers)
    this.url = ''
    this.redirected = false
    this.type = 'default'
    if (data == null || data instanceof ReadableStream) this.body = data
    else {
      const bytes = asBytes(data).slice()
      this.body = new ReadableStream({start(c) { if (bytes.length) c.enqueue(bytes); c.close() }})
      const type = data instanceof Blob ? data.type : typeof data === 'string' ? 'text/plain;charset=UTF-8' : ''
      if (type && !this.headers.has('content-type')) this.headers.set('content-type', type)
    }
  }
  static json(value, init = {}) {
    const headers = new Headers(init.headers)
    if (!headers.has('content-type')) headers.set('content-type', 'application/json')
    return new Response(JSON.stringify(value), {...init, headers})
  }
  get [Symbol.toStringTag]() { return 'Response' }
  get ok() { return this.status >= 200 && this.status < 300 }
  get bodyUsed() { return Boolean(this.body?._disturbed) }
  clone() {
    if (this.bodyUsed || this.body?.locked) throw new TypeError('response body is already in use')
    const [left, right] = this.body ? this.body.tee() : [null, null]
    this.body = left
    const result = new Response(right, this)
    result.url = this.url
    result.type = this.type
    result.redirected = this.redirected
    responseRequests.set(result, responseRequests.get(this))
    return result
  }
  async bytes() {
    if (!this.body) return new Uint8Array()
    if (this.bodyUsed || this.body.locked) throw new TypeError('response body is already in use')
    const id = responseRequests.get(this)
    if (id) host.bufferFetch(id)
    const reader = this.body.getReader()
    const chunks = []
    let length = 0
    for (;;) {
      const {done, value} = await reader.read()
      if (done) break
      chunks.push(value)
      length += value.length
    }
    const result = new Uint8Array(length)
    let offset = 0
    for (const chunk of chunks) {
      result.set(chunk, offset)
      offset += chunk.length
    }
    return result
  }
  async text() { return new TextDecoder().decode(await this.bytes()) }
  async json() { return JSON.parse(await this.text()) }
  async arrayBuffer() { return (await this.bytes()).buffer }
  async blob() { return new Blob([await this.bytes()], {type: this.headers.get('content-type') || ''}) }
}

function fetchResponse(r, body, id) {
  const result = new Response(body, r)
  result.url = r.url
  result.type = new URL(r.url).origin === location.origin ? 'basic' : 'cors'
  responseRequests.set(result, id)
  return result
}
