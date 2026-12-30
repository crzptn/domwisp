const databaseStates = new Map()

function idbError(name) { return new DOMException(name, name) }
function idbNames(values) {
  const names = [...values].sort()
  Object.defineProperties(names, {
    contains: {value: name => names.includes(String(name))},
    item: {value: index => names[index] ?? null}
  })
  return names
}

function databaseState(name) {
  if (!databaseStates.has(name)) {
    const stored = host.database('get', name, '')
    const data = stored ? JSON.parse(stored) : {version: 0, stores: []}
    databaseStates.set(name, {name, data, connections: new Set(), queue: []})
  }
  return databaseStates.get(name)
}

function enqueueDatabase(state, start) {
  if (state.queue.push(start) === 1) tasks.push(start)
}
function nextDatabase(state) {
  state.queue.shift()
  if (state.queue.length) tasks.push(state.queue[0])
}

class IDBVersionChangeEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.oldVersion = init.oldVersion || 0
    this.newVersion = init.newVersion ?? null
  }
}

class IDBRequest extends EventTarget {
  constructor(source = null, tx = null) {
    super()
    this.source = source
    this.transaction = tx
    this.readyState = 'pending'
  }
  get result() {
    if (this.readyState === 'pending') throw idbError('InvalidStateError')
    return this.value
  }
  get error() {
    if (this.readyState === 'pending') throw idbError('InvalidStateError')
    return this.failure ?? null
  }
  deliver(value, error = null) {
    this.value = value
    this.failure = error
    this.readyState = 'done'
    const event = error ? new Event('error', {bubbles:true, cancelable:true}) : new Event('success')
    this.dispatchEvent(event)
    return event
  }
}
class IDBOpenDBRequest extends IDBRequest {}

class IDBFactory {
  cmp(a, b) { return compareKeys(idbKey(a), idbKey(b)) }
  async databases() {
    return Array.from(host.database('keys', '', '') || [], name => ({name, version: databaseState(name).data.version}))
  }
  open(name, version) {
    if (version !== undefined) {
      version = Number(version)
      if (!Number.isSafeInteger(version) || version < 1) throw new TypeError('Invalid database version')
    }
    return openDatabase(String(name), version)
  }
  deleteDatabase(name) { return openDatabase(String(name), null) }
}

function openDatabase(name, requested) {
  const state = databaseState(name)
  const request = new IDBOpenDBRequest()
  enqueueDatabase(state, () => {
    const oldVersion = state.data.version
    const newVersion = requested === undefined ? oldVersion || 1 : requested
    function finish(db, error) {
      request.transaction = null
      if (db) state.connections.add(db)
      request.deliver(db, error)
      nextDatabase(state)
    }
    if (newVersion !== null && newVersion < oldVersion) return finish(undefined, idbError('VersionError'))
    if (oldVersion === newVersion) return finish(new IDBDatabase(state))
    const change = {oldVersion, newVersion}
    function upgrade() {
      state.unblock = null
      if (newVersion === null) {
        host.database('remove', name, '')
        state.data = {version: 0, stores: []}
        return finish()
      }
      const db = new IDBDatabase(state)
      const tx = db.upgrade = new IDBTransaction(db, db.objectStoreNames, 'versionchange')
      request.transaction = tx
      request.readyState = 'done'
      request.value = db
      tx.start(error => {
        db.upgrade = null
        if (error || db.closed) finish(undefined, idbError('AbortError'))
        else finish(db)
      })
      tx.data.version = newVersion
      const event = new IDBVersionChangeEvent('upgradeneeded', change)
      request.dispatchEvent(event)
      if (listenerFailures.has(event)) tx.fail(idbError('AbortError'))
    }
    for (const db of [...state.connections]) db.dispatchEvent(new IDBVersionChangeEvent('versionchange', change))
    if (!state.connections.size) return upgrade()
    state.unblock = upgrade
    request.dispatchEvent(new IDBVersionChangeEvent('blocked', change))
  })
  return request
}

class IDBDatabase extends EventTarget {
  constructor(state) {
    super()
    this.state = state
    this.name = state.name
  }
  get schema() { return this.upgrade?.data ?? this.state.data }
  get version() { return this.schema.version }
  get objectStoreNames() { return idbNames(this.schema.stores.map(store => store.name)) }
  createObjectStore(name, options = {}) {
    if (!this.upgrade?.active) throw idbError('InvalidStateError')
    name = String(name)
    if (this.objectStoreNames.contains(name)) throw idbError('ConstraintError')
    const keyPath = normalizePath(options.keyPath ?? null)
    const autoIncrement = !!options.autoIncrement
    if (autoIncrement && (Array.isArray(keyPath) || keyPath === '')) throw idbError('InvalidAccessError')
    this.schema.stores.push({name, keyPath, autoIncrement, next:1, records:[], indexes:[]})
    return this.upgrade.objectStore(name)
  }
  deleteObjectStore(name) {
    if (!this.upgrade?.active) throw idbError('InvalidStateError')
    if (!this.objectStoreNames.contains(name)) throw idbError('NotFoundError')
    this.schema.stores = this.schema.stores.filter(s => s.name !== String(name))
    this.upgrade.handles.delete(String(name))
  }
  transaction(names, mode = 'readonly') {
    if (this.upgrade || this.closed) throw idbError('InvalidStateError')
    if (!['readonly','readwrite'].includes(mode)) throw new TypeError('Invalid transaction mode')
    if (typeof names === 'string') names = [names]
    names = [...new Set(Array.from(names, String))]
    if (!names.length) throw idbError('InvalidAccessError')
    if (names.some(n => !this.objectStoreNames.contains(n))) throw idbError('NotFoundError')
    const tx = new IDBTransaction(this, names, mode)
    enqueueDatabase(this.state, () => tx.start(() => nextDatabase(this.state)))
    return tx
  }
  close() {
    this.closed = true
    this.state.connections.delete(this)
    if (!this.state.connections.size && this.state.unblock) {
      tasks.push(this.state.unblock)
      this.state.unblock = null
    }
  }
}

// Transactions for one database run in order. A write becomes visible only
// after its last request and the microtasks from that request have finished.
class IDBTransaction extends EventTarget {
  constructor(db, names, mode) {
    super()
    this.db = db
    this.names = names
    this.mode = mode
    this.durability = 'default'
    this.active = true
    this.error = null
    this.queue = []
    this.handles = new Map()
  }
  get objectStoreNames() { return this.mode === 'versionchange' ? this.db.objectStoreNames : idbNames(this.names) }
  objectStore(name) {
    name = String(name)
    if (!this.active) throw idbError('InvalidStateError')
    if (!this.objectStoreNames.contains(name)) throw idbError('NotFoundError')
    if (!this.handles.has(name)) this.handles.set(name, new IDBObjectStore(this, name))
    return this.handles.get(name)
  }
  request(source, write, run, request = new IDBRequest(source, this)) {
    if (!this.active) throw idbError('TransactionInactiveError')
    if (write && this.mode === 'readonly') throw idbError('ReadOnlyError')
    this.queue.push({request, run})
    return request
  }
  abort() {
    if (!this.active) throw idbError('InvalidStateError')
    this.fail(idbError('AbortError'))
  }
  fail(error) { this.error = error; this.active = false }
  commit() {
    if (!this.active) throw idbError('InvalidStateError')
    this.active = false
  }
  start(done) {
    const data = this.db.state.data
    this.data = this.mode === 'readonly' ? data : JSON.parse(JSON.stringify(data))
    this.done = done
    tasks.push(() => this.step())
  }
  step() {
    if (!this.error && this.queue.length) {
      const {request,run} = this.queue.shift()
      let value, error = null
      try { value = run(request) } catch (err) { error = err }
      const event = request.deliver(value, error)
      if (listenerFailures.has(event)) this.fail(idbError('AbortError'))
      else if (error && !event.defaultPrevented) this.fail(error)
      tasks.push(() => this.step())
      return
    }
    this.active = false
    if (!this.error && this.mode !== 'readonly') {
      if (host.database('set', this.db.name, JSON.stringify(this.data))) this.db.state.data = this.data
      else this.error = idbError('QuotaExceededError')
    }
    if (this.error) {
      for (const {request} of this.queue) request.deliver(undefined, idbError('AbortError'))
      this.queue.length = 0
    }
    if (this.mode === 'versionchange') this.db.upgrade = null
    this.dispatchEvent(new Event(this.error ? 'abort' : 'complete', {bubbles: !!this.error}))
    this.done(this.error)
  }
}
const indexedDB = new IDBFactory()
