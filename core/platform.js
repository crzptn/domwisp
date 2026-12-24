// A deliberately small browser API. Native bridge and dispatch stay in this closure.
(function (host, root, url) {
  const objects = new Map(), ids = new WeakMap()
  const listeners = new WeakMap()
  const timers = new Map()
  let now = 0, timerID = 0

  function storage(tab) {
    const call = (op, key = '', value = '') => host.storage(tab, op, key, value)
    const keys = () => Array.from(call('keys') || [])
    const methods = {
      get length() { return call('length') },
      key(i) { return keys()[Number(i)] ?? null },
      getItem(k) { return call('get', String(k)) },
      setItem(k, v) {
        if (!call('set', String(k), String(v))) throw new Error('QuotaExceededError')
      },
      removeItem(k) { call('remove', String(k)) },
      clear() { call('clear') }
    }
    return new Proxy(Object.create(methods), {
      get(obj, k) { return k in obj ? obj[k] : methods.getItem(k) ?? undefined },
      set(obj, k, v) { methods.setItem(k, v); return true },
      deleteProperty(obj, k) { methods.removeItem(k); return true },
      has(obj, k) { return k in obj || methods.getItem(k) !== null },
      ownKeys: keys,
      getOwnPropertyDescriptor(obj, k) {
        const value = methods.getItem(k)
        if (value !== null) return {value, writable: true, configurable: true, enumerable: true}
      }
    })
  }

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
        current = current.parentNode
      }
      return !event.defaultPrevented
    }
  }

  function wrap(id) {
    if (!id) return null
    if (!objects.has(id)) {
      const obj = new Element()
      objects.set(id, obj)
      ids.set(obj, id)
    }
    return objects.get(id)
  }

  class Element extends EventTarget {
    get tagName() { return host.tag(ids.get(this)).toUpperCase() }
    get parentNode() { return wrap(host.parent(ids.get(this))) }
    get form() { return wrap(host.form(ids.get(this))) }
    getAttribute(k) { return host.get(ids.get(this), String(k).toLowerCase()) }
    hasAttribute(k) { return this.getAttribute(k) !== null }
    setAttribute(k, v) { host.set(ids.get(this), String(k).toLowerCase(), String(v)) }
    removeAttribute(k) { host.unset(ids.get(this), String(k).toLowerCase()) }
    get textContent() { return host.text(ids.get(this)) }
    set textContent(v) { host.setText(ids.get(this), String(v)) }
    get innerText() { return this.textContent }
    set innerText(v) { this.textContent = v }
    get innerHTML() { return host.markup(ids.get(this)) }
    set innerHTML(v) { host.setMarkup(ids.get(this), String(v), 'replace') }
    insertAdjacentHTML(position, src) { host.setMarkup(ids.get(this), String(src), position.toLowerCase()) }
    get value() { return this.tagName === 'TEXTAREA' ? this.textContent : this.getAttribute('value') || '' }
    set value(v) {
      if (this.tagName === 'TEXTAREA') this.textContent = v
      else this.setAttribute('value', v)
    }
    get href() { return host.resolve(this.getAttribute('href') || '') }
    set href(href) { this.setAttribute('href', href) }
    querySelectorAll(s) { return Array.from(host.query(ids.get(this), s), wrap) }
    querySelector(s) { return this.querySelectorAll(s)[0] || null }
    get children() { return Array.from(host.children(ids.get(this)), wrap) }
    appendChild(node) { host.insert(ids.get(this), ids.get(node), false); return node }
    prepend(...nodes) {
      for (const node of nodes.reverse()) host.insert(ids.get(this), ids.get(node), true)
    }
    remove() { host.remove(ids.get(this)) }
    submit() { host.submit(ids.get(this), 0) }
    requestSubmit(button) {
      const event = new Event('submit', {bubbles: true, cancelable: true})
      event.submitter = button || null
      if (this.dispatchEvent(event)) host.submit(ids.get(this), ids.get(button) || 0)
    }
    click() {
      if (this.disabled) return
      const toggle = this.type === 'checkbox' || this.type === 'radio'
      const previous = this.checked
      if (toggle) this.checked = this.type === 'radio' || !previous
      if (!this.dispatchEvent(new Event('click', {bubbles: true, cancelable: true}))) {
        if (toggle) this.checked = previous
        return
      }
      if (toggle) changed(this)
      if (this.tagName === 'A' && this.hasAttribute('href')) host.navigate(this.getAttribute('href'))
      if ((this.tagName === 'BUTTON' && !this.type) || this.type === 'submit') {
        if (this.form) this.form.requestSubmit(this)
      }
    }
  }

  for (const prop of ['id', 'name', 'type', 'className', 'action', 'method', 'lang']) {
    const key = prop === 'className' ? 'class' : prop
    Object.defineProperty(Element.prototype, prop, {
      get() {
        const value = this.getAttribute(key) || ''
        return key === 'type' ? value.toLowerCase() : value
      },
      set(v) { this.setAttribute(key, v) }
    })
  }
  for (const key of ['disabled', 'checked', 'hidden']) {
    Object.defineProperty(Element.prototype, key, {
      get() { return this.hasAttribute(key) },
      set(v) { if (v) this.setAttribute(key, ''); else this.removeAttribute(key) }
    })
  }

  const document = wrap(root)
  document.createElement = name => wrap(host.create(name))
  document.getElementById = id => wrap(host.byID(id))
  document.readyState = 'loading'
  Object.defineProperties(document, {
    cookie: {get: () => host.cookie(), set: v => host.setCookie(String(v))},
    body: {get: () => document.querySelector('body')},
    head: {get: () => document.querySelector('head')},
    documentElement: {get: () => document.querySelector('html')},
    title: {
      get: () => document.querySelector('title')?.textContent || '',
      set(v) {
        const el = document.querySelector('title') || document.head.appendChild(document.createElement('title'))
        el.textContent = v
      }
    }
  })
  const location = {
    get href() { return url },
    set href(v) { host.navigate(v) },
    assign(v) { host.navigate(v) },
    replace(v) { host.navigate(v) },
    toString() { return url }
  }
  for (const obj of [globalThis, document]) {
    Object.defineProperty(obj, 'location', {get: () => location, set: v => host.navigate(v)})
  }
  const noop = () => {}
  Object.assign(globalThis, {
    window: globalThis, self: globalThis, document, Event, EventTarget, Element,
    navigator: {language: 'en-US', languages: ['en-US', 'en'], userAgent: 'domwisp/0.1'},
    localStorage: storage(false), sessionStorage: storage(true),
    console: {log: noop, debug: noop, warn: noop, error: noop, info: noop},
    addEventListener: EventTarget.prototype.addEventListener.bind(globalThis),
    removeEventListener: EventTarget.prototype.removeEventListener.bind(globalThis),
    dispatchEvent: EventTarget.prototype.dispatchEvent.bind(globalThis),
    setTimeout(fn, ms, ...args) {
      const id = ++timerID
      timers.set(id, {at: now + Math.max(0, Number(ms) || 0), run: () => fn(...args)})
      return id
    },
    clearTimeout(id) { timers.delete(id) },
    async fetch(input, options = {}) {
      if (options.credentials && options.credentials !== 'same-origin' && options.credentials !== 'include') {
        throw new TypeError('unsupported credentials mode')
      }
      const headers = Object.create(null)
      for (const key of Object.keys(options.headers || {})) headers[key.toLowerCase()] = options.headers[key]
      const r = host.fetch(String(input), options.method || 'GET', options.body || '',
        headers['content-type'] || 'text/plain', headers.authorization || '', headers['x-csrf-token'] || '')
      if (!r) throw new TypeError('request failed')
      return {
        status: r.status, ok: r.status >= 200 && r.status < 300, url: r.url,
        text: async () => r.body, json: async () => JSON.parse(r.body)
      }
    }
  })
  function changed(node) {
    for (const type of ['input', 'change']) node.dispatchEvent(new Event(type, {bubbles: true}))
  }
  return function dispatch(op, ref, ms) {
    if (op === 'click') wrap(ref).click()
    if (op === 'fill') changed(wrap(ref))
    if (op === 'open') {
      document.readyState = 'interactive'
      document.dispatchEvent(new Event('DOMContentLoaded'))
      document.readyState = 'complete'
      dispatchEvent(new Event('load'))
    }
    if (op === 'wait') {
      const end = now + ms
      for (let i = 0; i < 1000; i++) {
        let next
        for (const entry of timers) {
          if (entry[1].at <= end && (!next || entry[1].at < next[1].at)) next = entry
        }
        if (!next) { now = end; return }
        timers.delete(next[0])
        now = next[1].at
        next[1].run()
      }
      throw new Error('timer limit reached')
    }
  }
})
