const urls = new WeakMap()
const params = new WeakMap()

function parseQuery(input) {
  const decode = host.decodeForm
  const pairs = []
  for (const entry of input.replace(/^\?/, '').split('&')) {
    if (!entry) continue
    const i = entry.indexOf('=')
    pairs.push(i < 0 ? [decode(entry), ''] : [decode(entry.slice(0, i)), decode(entry.slice(i + 1))])
  }
  return pairs
}

function syncQuery(list) {
  const owner = params.get(list).owner
  if (owner) urls.get(owner).data.setsearch(list.toString())
}

class URLSearchParams {
  get [Symbol.toStringTag]() { return 'URLSearchParams' }
  constructor(init = '') {
    const state = {pairs: []}
    params.set(this, state)
    if (init === null) return
    if (typeof init !== 'object' && typeof init !== 'function') {
      state.pairs = parseQuery(String(init))
    } else if (init[Symbol.iterator] !== undefined) {
      for (const entry of init) {
        if (!entry || typeof entry === 'string' || !entry[Symbol.iterator]) throw new TypeError('expected a pair')
        const pair = Array.from(entry)
        if (pair.length !== 2) throw new TypeError('expected a pair')
        state.pairs.push([String(pair[0]), String(pair[1])])
      }
    } else {
      for (const key of Object.keys(init)) state.pairs.push([key, String(init[key])])
    }
  }
  get size() { return params.get(this).pairs.length }
  append(name, value) {
    if (arguments.length < 2) throw new TypeError('expected name and value')
    params.get(this).pairs.push([String(name), String(value)])
    syncQuery(this)
  }
  get(name) {
    if (!arguments.length) throw new TypeError('expected name')
    name = String(name)
    return params.get(this).pairs.find(([key]) => key === name)?.[1] ?? null
  }
  getAll(name) {
    if (!arguments.length) throw new TypeError('expected name')
    name = String(name)
    return params.get(this).pairs.filter(([key]) => key === name).map(pair => pair[1])
  }
  has(name, value) {
    if (!arguments.length) throw new TypeError('expected name')
    return value === undefined ? this.get(name) !== null : this.getAll(name).includes(String(value))
  }
  delete(name, value) {
    if (!arguments.length) throw new TypeError('expected name')
    name = String(name)
    if (value !== undefined) value = String(value)
    const state = params.get(this)
    state.pairs = state.pairs.filter(([k, v]) => k !== name || (value !== undefined && v !== value))
    syncQuery(this)
  }
  set(name, value) {
    if (arguments.length < 2) throw new TypeError('expected name and value')
    name = String(name)
    value = String(value)
    const state = params.get(this)
    const first = state.pairs.findIndex(([key]) => key === name)
    if (first < 0) state.pairs.push([name, value])
    else {
      state.pairs[first][1] = value
      state.pairs = state.pairs.filter(([key], i) => key !== name || i === first)
    }
    syncQuery(this)
  }
  sort() {
    params.get(this).pairs.sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0)
    syncQuery(this)
  }
  *entries() {
    for (let i = 0; i < this.size; i++) yield params.get(this).pairs[i].slice()
  }
  *keys() { for (const [key] of this) yield key }
  *values() { for (const [, value] of this) yield value }
  [Symbol.iterator]() { return this.entries() }
  forEach(fn, receiver) {
    if (typeof fn !== 'function') throw new TypeError('expected callback')
    for (const [key, value] of this) fn.call(receiver, value, key, this)
  }
  toString() {
    return params.get(this).pairs.map(([k, v]) => host.encodeForm(k) + '=' + host.encodeForm(v)).join('&')
  }
}

function parseURL(input, base) {
  const raw = String(input)
  const href = base === undefined ? '' : String(base)
  if (base !== undefined && !href) return null
  return host.parseURL(raw, href)
}

class URL {
  get [Symbol.toStringTag]() { return 'URL' }
  constructor(input, base) {
    const data = parseURL(input, base)
    if (!data) throw new TypeError('invalid URL')
    urls.set(this, {data})
  }
  static canParse(input, base) { return !!parseURL(input, base) }
  static parse(input, base) {
    try { return new URL(input, base) } catch { return null }
  }
  get href() { return urls.get(this).data.href() }
  set href(value) {
    const data = parseURL(value)
    if (!data) throw new TypeError('invalid URL')
    const state = urls.get(this)
    state.data = data
    if (state.list) params.get(state.list).pairs = parseQuery(data.search())
  }
  get origin() {
    if (['http:', 'https:', 'ws:', 'wss:', 'ftp:'].includes(this.protocol)) return this.protocol + '//' + this.host
    if (this.protocol === 'blob:' && /^https?:/.test(this.pathname)) return URL.parse(this.pathname)?.origin ?? 'null'
    return 'null'
  }
  get searchParams() {
    const state = urls.get(this)
    if (!state.list) {
      state.list = new URLSearchParams(this.search)
      params.get(state.list).owner = this
    }
    return state.list
  }
  toString() { return this.href }
  toJSON() { return this.href }
}

for (const key of ['protocol', 'username', 'password', 'host', 'hostname', 'port', 'pathname', 'search', 'hash']) {
  Object.defineProperty(URL.prototype, key, {
    configurable: true, enumerable: true,
    get() { return urls.get(this).data[key]() },
    set(value) {
      const state = urls.get(this)
      state.data['set' + key](String(value))
      if (key === 'search' && state.list) params.get(state.list).pairs = parseQuery(state.data.search())
    }
  })
}
