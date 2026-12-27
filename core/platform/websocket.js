class MessageEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.data = init.data ?? null
    this.origin = init.origin || ''
    this.lastEventId = init.lastEventId || ''
    this.source = init.source ?? null
    this.ports = init.ports || []
  }
}

class CloseEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.wasClean = !!init.wasClean
    this.code = init.code || 0
    this.reason = init.reason || ''
  }
}

const socketStates = new WeakMap()

function socketError(name, message) {
  return Object.assign(new Error(message), {name})
}

function socketEvent(socket, kind, value, code) {
  const state = socketStates.get(socket)
  if (state.readyState === 3) return
  if (kind === 'close') {
    state.readyState = 3
    try {
      if (code === 1006) socket.dispatchEvent(new Event('error'))
    } finally {
      socket.dispatchEvent(new CloseEvent('close', {code, reason: value, wasClean: code !== 1006}))
    }
    return
  }
  if (state.readyState === 2) return
  if (kind === 'open') {
    state.readyState = 1
    state.protocol = value
    socket.dispatchEvent(new Event('open'))
    return
  }
  const data = kind === 'binary' && state.binaryType === 'blob' ? new Blob([value]) : value
  socket.dispatchEvent(new MessageEvent('message', {data, origin: state.origin}))
}

class WebSocket extends EventTarget {
  constructor(input, protocols = []) {
    super()
    const target = URL.parse(input, document.baseURI)
    if (!target || target.username || target.password || target.href.includes('#')) {
      throw new SyntaxError('invalid WebSocket URL')
    }
    if (target.protocol === 'http:') target.protocol = 'ws:'
    if (target.protocol === 'https:') target.protocol = 'wss:'
    if (target.protocol !== 'ws:' && target.protocol !== 'wss:') throw new SyntaxError('invalid WebSocket scheme')
    const names = typeof protocols === 'string' ? [protocols] : Array.from(protocols, String)
    if (new Set(names).size !== names.length || names.some(name => !/^[!#$%&'*+.^_~|\x60A-Za-z0-9-]+$/.test(name))) {
      throw new SyntaxError('invalid WebSocket protocol')
    }
    const state = {url: target.href, origin: target.origin, protocol: '', readyState: 0, binaryType: 'blob'}
    socketStates.set(this, state)
    const receive = (kind, data, code) => socketEvent(this, kind, data, code)
    state.id = host.openSocket(state.url, names, receive)
    if (!state.id) tasks.push(() => receive('close', '', 1006))
  }
  get url() { return socketStates.get(this).url }
  get protocol() { return socketStates.get(this).protocol }
  get extensions() { return '' }
  get readyState() { return socketStates.get(this).readyState }
  get bufferedAmount() { return host.socketBuffered(socketStates.get(this).id) }
  get binaryType() { return socketStates.get(this).binaryType }
  set binaryType(value) {
    if (value === 'blob' || value === 'arraybuffer') socketStates.get(this).binaryType = value
  }
  send(data) {
    const state = socketStates.get(this)
    if (state.readyState === 0) throw socketError('InvalidStateError', 'WebSocket is connecting')
    if (state.readyState !== 1) return
    const binary = data instanceof Blob || data instanceof ArrayBuffer || ArrayBuffer.isView(data)
    if (!host.sendSocket(state.id, asBytes(data), binary)) {
      throw socketError('QuotaExceededError', 'WebSocket send buffer is full')
    }
  }
  close(code = 1000, reason = '') {
    code = Number(code)
    reason = String(reason)
    if (!Number.isInteger(code) || (code !== 1000 && (code < 3000 || code > 4999))) {
      throw socketError('InvalidAccessError', 'invalid WebSocket close code')
    }
    if (asBytes(reason).length > 123) throw new SyntaxError('WebSocket close reason is too long')
    const state = socketStates.get(this)
    if (state.readyState >= 2) return
    const connecting = state.readyState === 0
    state.readyState = 2
    host.closeSocket(state.id, connecting ? 0 : code, reason)
    if (connecting) tasks.push(() => socketEvent(this, 'close', '', 1006))
  }
}

for (const target of [WebSocket, WebSocket.prototype]) {
  Object.assign(target, {CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3})
}
