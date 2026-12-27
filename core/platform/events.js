const listeners = new WeakMap()

class Event {
  constructor(type, options = {}) {
    this.type = type
    this.bubbles = !!options.bubbles
    this.cancelable = !!options.cancelable
    this.defaultPrevented = false
  }
  preventDefault() { if (this.cancelable) this.defaultPrevented = true }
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

class EventTarget {
  addEventListener(type, fn) {
    if (!listeners.has(this)) listeners.set(this, new Map())
    const list = listeners.get(this)
    if (!list.has(type)) list.set(type, new Set())
    list.get(type).add(fn)
  }
  removeEventListener(type, fn) {
    listeners.get(this)?.get(type)?.delete(fn)
  }
  dispatchEvent(event) {
    event.target = this
    let current = this
    while (current) {
      event.currentTarget = current
      const type = event.type
      let handler = current['on' + type]
      if (!handler && current instanceof Element && current.hasAttribute('on' + type)) {
        handler = new Function('event', current.getAttribute('on' + type))
      }
      if (handler && handler.call(current, event) === false) event.preventDefault()
      for (const fn of listeners.get(current)?.get(type) || []) fn.call(current, event)
      if (!event.bubbles || event.stopped) break
      current = current === document ? globalThis : current.parentNode
    }
    return !event.defaultPrevented
  }
}

function changed(node) {
  for (const type of ['input', 'change']) node.dispatchEvent(new Event(type, {bubbles: true}))
}
