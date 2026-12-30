const listenerFailures = new WeakSet()
const listeners = new WeakMap()

class Event {
  constructor(type, options = {}) {
    this.type = type
    this.bubbles = !!options.bubbles
    this.cancelable = !!options.cancelable
    this.composed = !!options.composed
    this.defaultPrevented = false
    this.eventPhase = 0
    this.timeStamp = host.now()
  }
  preventDefault() { if (this.cancelable) this.defaultPrevented = true }
  composedPath() { return this.path?.slice() || [] }
  stopImmediatePropagation() { this.immediate = this.stopped = true }
  stopPropagation() { this.stopped = true }
}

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

class InputEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.data = init.data ?? null
    this.inputType = init.inputType || ''
    this.isComposing = !!init.isComposing
    this.ranges = init.targetRanges || []
  }
  getTargetRanges() { return [...this.ranges] }
}

function eventKey(type, options) {
  return (options === true || options?.capture ? '+' : '-') + type
}

function invokeListeners(current, event, capture) {
  event.currentTarget = current
  const type = event.type
  if (!capture && !event.immediate) {
    try {
      let handler = current['on' + type]
      if (!handler && current instanceof Element && current.hasAttribute('on' + type)) {
        handler = new Function('event', current.getAttribute('on' + type))
      }
      if (typeof handler === 'function') {
        if (current === globalThis && event instanceof ErrorEvent && type === 'error') {
          if (handler.call(current, event.message, event.filename, event.lineno, event.colno, event.error) === true) event.preventDefault()
        } else if (handler.call(current, event) === false) event.preventDefault()
      }
    } catch (error) { listenerFailures.add(event); reportError(error) }
  }
  const list = listeners.get(current)?.get(eventKey(type, capture))
  if (!list) return
  for (const [fn, options] of [...list]) {
    if (event.immediate) break
    if (!list.has(fn)) continue
    if (options?.once) list.delete(fn)
    try {
      if (typeof fn === 'function') fn.call(current, event)
      else fn.handleEvent(event)
    } catch (error) { listenerFailures.add(event); reportError(error) }
  }
}

class EventTarget {
  addEventListener(type, fn, options) {
    if (fn == null || options?.signal?.aborted) return
    if (!listeners.has(this)) listeners.set(this, new Map())
    const list = listeners.get(this), key = eventKey(type, options)
    if (!list.has(key)) list.set(key, new Map())
    const handlers = list.get(key)
    if (handlers.has(fn)) return
    handlers.set(fn, options)
    options?.signal?.addEventListener('abort', () => handlers.delete(fn), {once: true})
  }
  removeEventListener(type, fn, options) {
    listeners.get(this)?.get(eventKey(type, options))?.delete(fn)
  }
  dispatchEvent(event) {
    event.target = this
    const path = event.path = [this]
    if (this instanceof Node) {
      let node = this
      while (node.parentNode) {
        node = node.parentNode
        path.push(node)
      }
      if (node === document) path.push(globalThis)
    } else if (this instanceof IDBRequest && this.transaction) {
      path.push(this.transaction, this.transaction.db)
    } else if (this instanceof IDBTransaction) {
      path.push(this.db)
    }
    try {
      event.eventPhase = 1
      for (let i = path.length - 1; i > 0 && !event.stopped; i--) invokeListeners(path[i], event, true)
      if (!event.stopped) {
        event.eventPhase = 2
        invokeListeners(this, event, true)
        invokeListeners(this, event, false)
      }
      if (event.bubbles) {
        event.eventPhase = 3
        for (let i = 1; i < path.length && !event.stopped; i++) invokeListeners(path[i], event, false)
      }
      return !event.defaultPrevented
    } finally {
      event.path = event.currentTarget = null
      event.eventPhase = 0
      event.stopped = event.immediate = false
    }
  }
}

function fillEditor(target, text) {
  selection.selectAllChildren(target)
  const options = {bubbles: true, composed: true, data: text || null, inputType: text ? 'insertText' : 'deleteContentBackward'}
  const event = new InputEvent('beforeinput', {...options, cancelable: true, targetRanges: [selection.getRangeAt(0)]})
  if (!target.dispatchEvent(event)) return
  target.textContent = text
  selection.collapse(target.firstChild || target, text.length)
  target.dispatchEvent(new InputEvent('input', options))
  target.dispatchEvent(new Event('change', {bubbles: true}))
  document.dispatchEvent(new Event('selectionchange'))
}

function changed(node) {
  for (const type of ['input', 'change']) node.dispatchEvent(new Event(type, {bubbles: true}))
}

const exceptionNames = ['', 'IndexSizeError', '', 'HierarchyRequestError', 'WrongDocumentError',
  'InvalidCharacterError', '', 'NoModificationAllowedError', 'NotFoundError', 'NotSupportedError',
  'InUseAttributeError', 'InvalidStateError', 'SyntaxError', 'InvalidModificationError',
  'NamespaceError', 'InvalidAccessError', '', 'TypeMismatchError', 'SecurityError', 'NetworkError',
  'AbortError', 'URLMismatchError', 'QuotaExceededError', 'TimeoutError', 'InvalidNodeTypeError', 'DataCloneError']

class DOMException extends Error {
  constructor(message = '', name = 'Error') {
    super(message)
    this.name = String(name)
  }
  get code() { return Math.max(0, exceptionNames.indexOf(this.name)) }
  get [Symbol.toStringTag]() { return 'DOMException' }
}
