function idbKey(value, ancestors = new Set()) {
  if (typeof value === 'number' && !Number.isNaN(value) || typeof value === 'string') return value
  if (value instanceof Date && !Number.isNaN(value.getTime())) return new Date(value.getTime())
  if (value instanceof ArrayBuffer) return value.slice(0)
  if (ArrayBuffer.isView(value)) return value.buffer.slice(value.byteOffset, value.byteOffset + value.byteLength)
  if (!Array.isArray(value) || ancestors.has(value)) throw idbError('DataError')
  ancestors.add(value)
  const keys = Array.from(value, v => idbKey(v, ancestors))
  ancestors.delete(value)
  return keys
}

function keyType(value) {
  return typeof value === 'number' ? 1 : value instanceof Date ? 2 :
    typeof value === 'string' ? 3 : value instanceof ArrayBuffer ? 4 : 5
}
function compareKeys(a, b) {
  const kind = keyType(a)
  if (kind !== keyType(b)) return Math.sign(kind - keyType(b))
  if (kind < 4) return a < b ? -1 : a > b ? 1 : 0
  if (kind === 4) { a = new Uint8Array(a); b = new Uint8Array(b) }
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const cmp = compareKeys(a[i], b[i])
    if (cmp) return cmp
  }
  return Math.sign(a.length - b.length)
}

class IDBKeyRange {
  constructor(lower, upper, lowerOpen, upperOpen) {
    Object.assign(this, {lower, upper, lowerOpen: !!lowerOpen, upperOpen: !!upperOpen})
  }
  static only(k) { return IDBKeyRange.bound(k, k) }
  static lowerBound(k, open = false) { return new IDBKeyRange(idbKey(k), undefined, open, true) }
  static upperBound(k, open = false) { return new IDBKeyRange(undefined, idbKey(k), true, open) }
  static bound(a, b, left = false, right = false) {
    const cmp = indexedDB.cmp(a, b)
    if (cmp > 0 || (!cmp && (left || right))) throw idbError('DataError')
    return new IDBKeyRange(idbKey(a), idbKey(b), left, right)
  }
  includes(key) {
    key = idbKey(key)
    return (this.lower === undefined || compareKeys(key, this.lower) >= +this.lowerOpen) &&
      (this.upper === undefined || compareKeys(this.upper, key) >= +this.upperOpen)
  }
}

function normalizePath(path) {
  if (path === null) return null
  if (Array.isArray(path)) return path.map(k => normalizePath(String(k)))
  path = String(path)
  if (path && path.split('.').some(k => !/^[a-zA-Z_$][a-zA-Z0-9_$]*$/.test(k))) throw idbError('SyntaxError')
  return path
}
function pathKey(value, path) {
  if (Array.isArray(path)) return path.map(k => pathKey(value, k))
  if (path === '') return value
  for (const key of path.split('.')) {
    if (value == null || !Object.hasOwn(value, key)) return undefined
    value = value[key]
  }
  return value
}
function setPath(value, path, key) {
  const parts = path.split('.')
  for (let i = 0; i < parts.length; i++) {
    if (!value || typeof value !== 'object') throw idbError('DataError')
    const name = parts[i]
    if (!Object.hasOwn(value, name)) {
      Object.defineProperty(value, name, {value: i === parts.length - 1 ? key : {}, writable:true, enumerable:true, configurable:true})
    }
    value = value[name]
  }
}
function indexKeys(index, value) {
  const raw = pathKey(value, index.keyPath)
  const keys = []
  for (const entry of index.multiEntry && Array.isArray(raw) ? raw : [raw]) {
    try {
      const key = idbKey(entry)
      if (!keys.some(k => !compareKeys(k, key))) keys.push(key)
    } catch {}
  }
  return keys
}

function asRange(query, optional = false) {
  if (optional && query == null) return null
  return query instanceof IDBKeyRange ? query : IDBKeyRange.only(query)
}

class IDBSource {
  rows(range, direction = 'next') {
    const index = this instanceof IDBIndex
    const store = index ? this.objectStore : this
    const rows = []
    for (const record of store.schema.records) {
      const primary = decodeGraph(record.key)
      const keys = index ? indexKeys(this, decodeGraph(record.value)) : [primary]
      for (const key of keys) {
        if (!range || range.includes(key)) rows.push({key, primary, record})
      }
    }
    rows.sort((a,b) => compareKeys(a.key,b.key) || compareKeys(a.primary,b.primary))
    const sorted = direction.endsWith('unique') ? rows.filter((row,i) => !i || compareKeys(row.key, rows[i-1].key)) : rows
    return direction.startsWith('prev') ? sorted.reverse() : sorted
  }
  read(query, keys, many, count) {
    const range = asRange(query, many)
    return this.transaction.request(this, false, () => {
      const rows = this.rows(range).slice(0, many ? count || Infinity : 1)
      const values = rows.map(row => keys ? row.primary : decodeGraph(row.record.value))
      return many ? values : values[0]
    })
  }
  get(query) { return this.read(query, false, false) }
  getKey(query) { return this.read(query, true, false) }
  getAll(query, count) { return this.read(query, false, true, count) }
  getAllKeys(query, count) { return this.read(query, true, true, count) }
  count(query) {
    const range = asRange(query, true)
    return this.transaction.request(this, false, () => this.rows(range).length)
  }
  openCursor(query, direction = 'next') { return this.cursor(query, direction, IDBCursorWithValue) }
  openKeyCursor(query, direction = 'next') { return this.cursor(query, direction, IDBCursor) }
  cursor(query, direction, Cursor) {
    if (!['next','nextunique','prev','prevunique'].includes(direction)) throw new TypeError('Invalid cursor direction')
    const range = asRange(query, true)
    return this.transaction.request(this, false, request => new Cursor(request, this.rows(range, direction), direction).move(1))
  }
}

class IDBObjectStore extends IDBSource {
  constructor(transaction, name) {
    super()
    this.transaction = transaction
    this.name = name
  }
  get schema() {
    const data = this.transaction.data || this.transaction.db.schema
    const store = data.stores.find(s => s.name === this.name)
    if (!store) throw idbError('InvalidStateError')
    return store
  }
  get keyPath() { return this.schema.keyPath }
  get autoIncrement() { return this.schema.autoIncrement }
  get indexNames() { return idbNames(this.schema.indexes.map(i => i.name)) }
  index(name) {
    if (!this.indexNames.contains(name)) throw idbError('NotFoundError')
    return new IDBIndex(this, String(name))
  }
  createIndex(name, keyPath, options = {}) {
    if (this.transaction.mode !== 'versionchange' || !this.transaction.active) throw idbError('InvalidStateError')
    name = String(name)
    if (this.indexNames.contains(name)) throw idbError('ConstraintError')
    if (Array.isArray(keyPath) && options.multiEntry) throw idbError('InvalidAccessError')
    this.schema.indexes.push({name, keyPath: normalizePath(keyPath), multiEntry:!!options.multiEntry, unique:!!options.unique})
    const index = this.index(name)
    if (index.unique) {
      const rows = index.rows()
      if (rows.some((r,i) => i && !compareKeys(rows[i-1].key, r.key))) this.transaction.fail(idbError('ConstraintError'))
    }
    return index
  }
  deleteIndex(name) {
    if (this.transaction.mode !== 'versionchange' || !this.transaction.active) throw idbError('InvalidStateError')
    this.index(name)
    this.schema.indexes = this.schema.indexes.filter(i => i.name !== String(name))
  }
  add(value, key) { return this.write(value, key, true) }
  put(value, key) { return this.write(value, key, false) }
  write(value, key, add) {
    const path = this.keyPath
    if (path !== null && key !== undefined) throw idbError('DataError')
    value = structuredClone(value)
    if (path !== null) key = pathKey(value, path)
    if (key !== undefined || !this.autoIncrement) key = idbKey(key)
    return this.transaction.request(this, true, () => {
      const store = this.schema
      if (key === undefined) {
        if (store.next > Number.MAX_SAFE_INTEGER) throw idbError('ConstraintError')
        key = store.next
        if (path !== null) setPath(value, path, key)
      }
      const pos = store.records.findIndex(record => !compareKeys(decodeGraph(record.key),key))
      if (add && pos >= 0) throw idbError('ConstraintError')
      for (const index of store.indexes) {
        if (!index.unique) continue
        const keys = indexKeys(index,value)
        for (const [i, other] of store.records.entries()) {
          if (i === pos) continue
          if (indexKeys(index,decodeGraph(other.value)).some(k => keys.some(v => !compareKeys(k,v)))) throw idbError('ConstraintError')
        }
      }
      if (store.autoIncrement && typeof key === 'number' && key >= store.next) store.next = Math.floor(Math.min(key,Number.MAX_SAFE_INTEGER)) + 1
      store.records[pos < 0 ? store.records.length : pos] = {key:encodeGraph(key,true), value:encodeGraph(value,true)}
      return key
    })
  }
  delete(query) {
    const range = asRange(query)
    return this.transaction.request(this, true, () => {
      this.schema.records = this.schema.records.filter(r => !range.includes(decodeGraph(r.key)))
    })
  }
  clear() { return this.transaction.request(this, true, () => { this.schema.records = [] }) }
}

class IDBIndex extends IDBSource {
  constructor(store, name) {
    super()
    this.objectStore = store
    this.transaction = store.transaction
    Object.assign(this, store.schema.indexes.find(index => index.name === name))
  }
}

class IDBCursor {
  constructor(request, rows, direction) {
    this.request = request
    this.source = request.source
    this.direction = direction
    this.rows = rows
    this.position = -1
  }
  get store() { return this.source.objectStore || this.source }
  move(count, key) {
    this.position += count
    const sign = this.direction.startsWith('prev') ? -1 : 1
    while (key !== undefined && this.position < this.rows.length && sign * compareKeys(this.rows[this.position].key,key) < 0) this.position++
    const row = this.rows[this.position]
    if (!row) return null
    this.key = row.key
    this.primaryKey = row.primary
    if (this instanceof IDBCursorWithValue) this.value = decodeGraph(row.record.value)
    return this
  }
  continue(key) {
    if (key !== undefined) {
      key = idbKey(key)
      if (compareKeys(key, this.key) !== (this.direction.startsWith('prev') ? -1 : 1)) throw idbError('DataError')
    }
    this.iterate(1, key)
  }
  advance(count) {
    if (!Number.isInteger(count) || count < 1) throw new TypeError('Invalid count')
    this.iterate(count)
  }
  iterate(count, key) {
    if (this.request.readyState !== 'done' || !this.request.value) throw idbError('InvalidStateError')
    this.source.transaction.request(this.source, false, () => this.move(count,key), this.request)
    this.request.readyState = 'pending'
  }
  delete() { return this.store.delete(this.primaryKey) }
  update(value) {
    if (this.store.keyPath === null) return this.store.put(value, this.primaryKey)
    if (indexedDB.cmp(pathKey(value,this.store.keyPath),this.primaryKey)) throw idbError('DataError')
    return this.store.put(value)
  }
}
class IDBCursorWithValue extends IDBCursor {}
