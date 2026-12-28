const headerLists = new WeakMap()
function headerName(key) {
  key = String(key).toLowerCase()
  if (!/^[a-z0-9!#$%&'*+.^_|~-]+$/.test(key)) throw new TypeError('invalid header name')
  return key
}
class Headers {
  constructor(init = {}) {
    headerLists.set(this, new Map())
    for (const entry of init[Symbol.iterator] ? init : Object.entries(init)) {
      if (entry.length !== 2) throw new TypeError('expected header pair')
      this.append(entry[0], entry[1])
    }
  }
  get(key) { return headerLists.get(this).get(headerName(key)) ?? null }
  has(key) { return headerLists.get(this).has(headerName(key)) }
  delete(key) { headerLists.get(this).delete(headerName(key)) }
  set(key, value) {
    value = String(value).trim()
    if (/[\r\n\x00]/.test(value)) throw new TypeError('invalid header value')
    headerLists.get(this).set(headerName(key), value)
  }
  append(key, value) {
    const old = this.get(key)
    this.set(key, old === null ? value : old + ', ' + String(value).trim())
  }
  *keys() { yield* [...headerLists.get(this).keys()].sort() }
  *entries() { for (const key of this.keys()) yield [key, this.get(key)] }
  *values() { for (const key of this.keys()) yield this.get(key) }
  [Symbol.iterator]() { return this.entries() }
  forEach(fn, receiver) { for (const [name, value] of this) fn.call(receiver, value, name, this) }
  get [Symbol.toStringTag]() { return 'Headers' }
}

class Request {
  constructor(input, options = {}) {
    const source = input instanceof Request ? input : {}
    this.url = new URL(source.url ?? input, document.baseURI).href
    this.method = String(options.method ?? source.method ?? 'GET').toUpperCase()
    this.headers = new Headers(options.headers ?? source.headers)
    this.credentials = options.credentials ?? source.credentials ?? 'same-origin'
    this.signal = options.signal ?? source.signal ?? new AbortController().signal
    this.body = options.body ?? source.body ?? null
    if ((this.method === 'GET' || this.method === 'HEAD') && this.body !== null) throw new TypeError('unexpected body')
  }
  clone() { return new Request(this) }
  get [Symbol.toStringTag]() { return 'Request' }
}
