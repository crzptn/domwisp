const objects = new Map(), ids = new WeakMap()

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
  get clientWidth() { return this === document.documentElement ? host.width : 0 }
  get clientHeight() { return this === document.documentElement ? host.height : 0 }
  get tagName() { return host.tag(ids.get(this)).toUpperCase() }
  get parentNode() { return wrap(host.parent(ids.get(this))) }
  get form() { return wrap(host.form(ids.get(this))) }
  getAttribute(k) { return host.get(ids.get(this), String(k).toLowerCase()) }
  hasAttribute(k) { return this.getAttribute(k) !== null }
  setAttribute(k, v) {
    k = String(k).toLowerCase()
    v = String(v)
    if (k === 'type' && this.type === 'file' && v.toLowerCase() !== 'file') clearFiles(this)
    host.set(ids.get(this), k, v)
  }
  removeAttribute(k) {
    k = String(k).toLowerCase()
    if (k === 'type' && this.type === 'file') clearFiles(this)
    host.unset(ids.get(this), k)
  }
  get textContent() { return host.text(ids.get(this)) }
  set textContent(v) { host.setText(ids.get(this), String(v)) }
  get innerText() { return this.textContent }
  set innerText(v) { this.textContent = v }
  get innerHTML() { return host.markup(ids.get(this)) }
  set innerHTML(v) { host.setMarkup(ids.get(this), String(v), 'replace') }
  insertAdjacentHTML(position, src) { host.setMarkup(ids.get(this), String(src), position.toLowerCase()) }
  get isContentEditable() { return host.editable(ids.get(this)) }
  get contentEditable() {
    if (this.isContentEditable) return this.getAttribute('contenteditable').toLowerCase() || 'true'
    return this.getAttribute('contenteditable')?.toLowerCase() === 'false' ? 'false' : 'inherit'
  }
  set contentEditable(v) {
    if (v === 'inherit') this.removeAttribute('contenteditable')
    else this.setAttribute('contenteditable', v)
  }
  get options() { return this.querySelectorAll('option') }
  get selectedOptions() {
    if (this.hasAttribute('multiple')) return this.options.filter(option => option.selected)
    const option = this.options[this.selectedIndex]
    return option ? [option] : []
  }
  get selectedIndex() { return host.selectedIndex(ids.get(this)) }
  get files() { return selectedFiles(this) }
  get value() {
    if (this.tagName === 'INPUT' && this.type === 'file') {
      return this.files.length ? 'C:\\fakepath\\' + this.files[0].name : ''
    }
    if (this.tagName === 'TEXTAREA') return this.textContent
    if (this.tagName === 'SELECT') return this.selectedOptions[0]?.value ?? ''
    if (this.tagName === 'OPTION' && !this.hasAttribute('value')) return this.textContent.trim().replace(/\s+/g, ' ')
    return this.getAttribute('value') || ''
  }
  set value(v) {
    if (this.tagName === 'INPUT' && this.type === 'file') {
      if (v != null && String(v) !== '') throw new Error('InvalidStateError')
      clearFiles(this)
      return
    }
    if (this.tagName === 'TEXTAREA') this.textContent = v
    else if (this.tagName === 'SELECT') {
      const options = this.options
      const match = options.find(option => option.value === String(v))
      for (const option of options) option.selected = option === match
    }
    else this.setAttribute('value', v)
  }
  focus() { if (!host.disabled(ids.get(this))) focusElement(this) }
  blur() { if (active === this) focusElement(null) }
  get src() { return this.hasAttribute('src') ? new URL(this.getAttribute('src'), document.baseURI).href : '' }
  set src(value) { this.setAttribute('src', value) }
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
    if (this.tagName === 'A' && this.hasAttribute('href')) navigateLocation(this.getAttribute('href'))
    if ((this.tagName === 'BUTTON' && !this.type) || this.type === 'submit') {
      if (this.form) this.form.requestSubmit(this)
    }
  }
}

for (const prop of ['id', 'name', 'type', 'className', 'action', 'method', 'lang', 'accept', 'integrity']) {
  const key = prop === 'className' ? 'class' : prop
  Object.defineProperty(Element.prototype, prop, {
    get() {
      const value = this.getAttribute(key) || ''
      return key === 'type' ? value.toLowerCase() : value
    },
    set(v) { this.setAttribute(key, v) }
  })
}
for (const key of ['disabled', 'checked', 'hidden', 'selected', 'multiple']) {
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
  currentScript: {get: () => wrap(host.currentScript())},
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
