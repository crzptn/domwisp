const ports = new WeakMap()

class MessagePort extends EventTarget {
  constructor() {
    super()
    ports.set(this, {peer: null, started: false, queue: [], listener: null})
  }
  set onmessage(fn) {
    ports.get(this).listener = fn
    if (fn) this.start()
  }
  get onmessage() { return ports.get(this).listener }
  start() {
    const port = ports.get(this)
    if (port.started) return
    port.started = true
    for (const send of port.queue) tasks.push(send)
    port.queue.length = 0
  }
  close() {
    const port = ports.get(this)
    if (port.peer) ports.get(port.peer).peer = null
    port.peer = null
    port.queue.length = 0
  }
  postMessage(value, transfer) {
    const other = ports.get(this).peer
    if (!other) return
    const data = structuredClone(value, Array.isArray(transfer) ? {transfer} : transfer)
    const port = ports.get(other)
    const send = () => {
      if (port.peer) other.dispatchEvent(new MessageEvent('message', {data}))
    }
    if (port.started) tasks.push(send)
    else port.queue.push(send)
  }
}

class MessageChannel {
  constructor() {
    this.port1 = new MessagePort()
    this.port2 = new MessagePort()
    ports.get(this.port1).peer = this.port2
    ports.get(this.port2).peer = this.port1
  }
}

let reportingError = false
function notifyError(error, filename = '', lineno = 0, colno = 0) {
  if (reportingError) return true
  reportingError = true
  try {
    let message = 'Script error'
    try {
      const value = error && typeof error === 'object' ? Object.getOwnPropertyDescriptor(error, 'message')?.value : error
      if (typeof value === 'string') message = value
    } catch {}
    return globalThis.dispatchEvent(new ErrorEvent('error', {cancelable: true, error, message, filename, lineno, colno}))
  } finally {
    reportingError = false
  }
}
function reportError(error) {
  if (notifyError(error)) host.reportError(error)
}
class ErrorEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.message = init.message || ''
    this.error = init.error
    this.filename = init.filename || ''
    this.lineno = init.lineno || 0
    this.colno = init.colno || 0
  }
}

class PromiseRejectionEvent extends Event {
  constructor(type, init) {
    super(type, init)
    this.promise = init.promise
    this.reason = init.reason
  }
}
const rejectedPromises = new WeakSet()
