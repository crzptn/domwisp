const sheets = new WeakMap()
const htmlNS = 'http://www.w3.org/1999/xhtml'
const svgNS = 'http://www.w3.org/2000/svg'
const mathNS = 'http://www.w3.org/1998/Math/MathML'

function insertAdjacent(target, position, node) {
  switch (position) {
    case 'beforebegin': return target.parentNode?.insertBefore(node, target) ?? null
    case 'afterbegin': return target.insertBefore(node, target.firstChild)
    case 'beforeend': return target.appendChild(node)
    case 'afterend': return target.parentNode?.insertBefore(node, target.nextSibling) ?? null
    default: throw new DOMException('Invalid position', 'SyntaxError')
  }
}

function elementClass(id) {
  const ns = host.namespace(id)
  if (ns === 'svg') return host.tag(id) === 'svg' ? SVGSVGElement : SVGElement
  return ns ? Element : htmlClasses.get(host.tag(id)) || HTMLElement
}

class Element extends ParentNode {
  attachShadow({mode}) {
    if (mode !== "open" && mode !== "closed") throw new TypeError("invalid shadow mode")
    if (shadowRoots.has(this)) throw new DOMException("Shadow root already attached", "NotSupportedError")
    const root = Object.setPrototypeOf(document.createDocumentFragment(), ShadowRoot.prototype)
    Object.defineProperties(root, {host: {value: this}, mode: {value: mode}})
    shadowRoots.set(this, root)
    hasShadowRoots = true
    return root
  }
  get shadowRoot() {
    const root = shadowRoots.get(this)
    return root?.mode === "open" ? root : null
  }
  get sheet() {
    const link = this.tagName === 'LINK' && this.hasAttribute('href') && /(?:^|\s)stylesheet(?:\s|$)/i.test(this.rel)
    if ((!link && this.tagName !== "STYLE") || !this.isConnected) return null
    if (!sheets.has(this)) {
      const sheet = new CSSStyleSheet()
      sheet.ownerNode = this
      if (!link) sheet.replaceSync(this.textContent)
      sheets.set(this, sheet)
    }
    if (link) sheets.get(this).href = this.href
    return sheets.get(this)
  }
  get style() { return inlineStyle(this) }
  set style(text) { this.style.cssText = text }
  get attributes() { return attributesFor(this) }
  getAttributeNode(name) { return this.attributes.getNamedItem(name) }
  removeAttributeNode(attr) {
    if (attr.ownerElement !== this || !this.hasAttribute(attr.name)) throw new DOMException("No such attribute", "NotFoundError")
    this.removeAttribute(attr.name)
    return attr
  }
  toggleAttribute(key, force) {
    const present = this.hasAttribute(key)
    const add = force === undefined ? !present : !!force
    if (add && !present) this.setAttribute(key, '')
    if (!add && present) this.removeAttribute(key)
    return add
  }
  get relList() { return classesFor(this, true) }
  get dataset() { return datasetFor(this) }
  get classList() { return classesFor(this) }
  set classList(value) { this.className = value }
  getAttributeNames() { return Array.from(host.attributeNames(nodeID(this)) || []) }
  get clientWidth() { return pixelSize(this, 'width') }
  get clientHeight() { return pixelSize(this, 'height') }
  getBoundingClientRect() { return new DOMRect(0, 0, this.clientWidth, this.clientHeight) }
  getClientRects() { return this.isConnected && !this.hidden && this.style.display !== 'none' ? [this.getBoundingClientRect()] : [] }
  get localName() { return host.tag(nodeID(this)) }
  get namespaceURI() {
    const ns = host.namespace(nodeID(this))
    return ns === 'svg' ? svgNS : ns === 'math' ? mathNS : ns === 'null' ? null : ns || htmlNS
  }
  matches(selector) {
    const text = String(selector).trim()
    const focus = /:focus(?:-visible|-within)?$/.exec(text)
    if (focus) return (!focus.index || host.matches(nodeID(this), text.slice(0, focus.index))) && matchesFocus(this, focus[0])
    return host.matches(nodeID(this), text)
  }
  closest(selector) {
    for (let el = this; el; el = el.parentElement) if (el.matches(selector)) return el
    return null
  }
  get tagName() { return this instanceof HTMLElement ? this.localName.toUpperCase() : this.localName }
  get form() { return wrap(host.form(ids.get(this))) }
  getAttribute(k) { return host.get(ids.get(this), attributeKey(this, k)) }
  getAttributeNS(ns, localName) {
    const name = qualifiedName(this, ns, localName)
    return name == null ? null : this.getAttribute(name)
  }
  hasAttributeNS(ns, localName) { return this.getAttributeNS(ns, localName) !== null }
  setAttributeNS(ns, name, value) {
    if (ns) setQualifiedName(this, ns, String(name))
    this.setAttribute(name, value)
  }
  removeAttributeNS(ns, localName) {
    const name = qualifiedName(this, ns, localName)
    if (name != null) this.removeAttribute(name)
    attributeNamespaces.get(this)?.get(ns)?.delete(String(localName))
  }
  hasAttribute(k) { return this.getAttribute(k) !== null }
  setAttribute(k, v) {
    k = attributeKey(this, k)
    v = String(v)
    if (k === 'type' && this.type === 'file' && v.toLowerCase() !== 'file') clearFiles(this)
    const oldValue = observing || customState.has(this) ? this.getAttribute(k) : null
    host.set(ids.get(this), k, v)
    if (observing) mutation(this, 'attributes', {attributeName: k, oldValue})
    attributeChanged(this, k, oldValue, v)
    queueResize(this)
  }
  removeAttribute(k) {
    k = attributeKey(this, k)
    if (k === 'type' && this.type === 'file') clearFiles(this)
    const oldValue = this.getAttribute(k)
    if (oldValue === null) return
    host.unset(ids.get(this), k)
    if (observing) mutation(this, 'attributes', {attributeName: k, oldValue})
    attributeChanged(this, k, oldValue, null)
    queueResize(this)
  }
  insertAdjacentElement(position, element) {
    if (!(element instanceof Element)) throw new TypeError("expected element")
    return insertAdjacent(this, String(position).toLowerCase(), element)
  }
  insertAdjacentHTML(position, src) {
    position = position.toLowerCase()
    if (!definitions.size && !observing) return host.setMarkup(ids.get(this), String(src), position)
    const outside = position === 'beforebegin' || position === 'afterend'
    const range = this.ownerDocument.createRange()
    range.selectNodeContents(outside ? this.parentNode : this)
    insertAdjacent(this, position, range.createContextualFragment(String(src)))
  }
  get innerText() { return this.textContent }
  set innerText(v) { this.textContent = v }
  get innerHTML() { return host.markup(ids.get(this)) }
  set innerHTML(v) { replaceContents(this, () => host.setMarkup(ids.get(this), String(v), 'replace')) }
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

for (const prop of ['id', 'name', 'type', 'className', 'action', 'method', 'lang', 'accept', 'integrity', 'rel']) {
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

const nodeClasses = {1: Element, 3: Text, 8: Comment, 9: Document, 10: Node, 11: DocumentFragment}
const document = wrap(root)
document.adoptedStyleSheets = []
document.readyState = 'loading'
document.visibilityState = 'visible'
document.hidden = false
document.hasFocus = () => true
document.referrer = ''
Object.defineProperties(document, {
  styleSheets: {value: liveList(() => document.querySelectorAll('style, link[rel]').map(el => el.sheet).filter(Boolean))},
  currentScript: {get: () => wrap(host.currentScript())},
  cookie: {get: () => host.cookie(), set: v => host.setCookie(String(v))}
})

class HTMLElement extends Element {
  constructor() { return constructElement(new.target) }
}
class SVGElement extends Element {}
class SVGSVGElement extends SVGElement {}
const htmlClasses = new Map()
for (const [tag, kind] of Object.entries({
  a: 'Anchor', button: 'Button', form: 'Form', iframe: 'IFrame', img: 'Image', input: 'Input',
  select: 'Select', option: 'Option', textarea: 'TextArea', div: 'Div', span: 'Span', label: 'Label',
  script: 'Script', style: 'Style', link: 'Link', canvas: 'Canvas', video: 'Video'
})) {
  const name = 'HTML' + kind + 'Element'
  const ctor = class extends HTMLElement {}
  Object.defineProperty(ctor, 'name', {value: name})
  Object.defineProperty(ctor.prototype, Symbol.toStringTag, {value: name})
  htmlClasses.set(tag, ctor)
  globalThis[name] = ctor
}

let templateOwner
class HTMLTemplateElement extends HTMLElement {
  get content() {
    templateOwner ??= Object.setPrototypeOf(new DocumentFragment(), Document.prototype)
    return ownedBy(wrap(host.templateContent(nodeID(this))), templateOwner)
  }
  get innerHTML() { return host.markup(nodeID(this.content)) }
  set innerHTML(value) { replaceContents(this.content, () => host.setMarkup(nodeID(this), String(value), 'replace')) }
  cloneNode(deep = false) {
    const copy = super.cloneNode(deep)
    if (deep) copy.content.appendChild(this.content.cloneNode(true))
    return copy
  }
}
htmlClasses.set('template', HTMLTemplateElement)
globalThis.HTMLTemplateElement = HTMLTemplateElement

function Image(width, height) {
  const el = document.createElement('img')
  if (width !== undefined) el.setAttribute('width', width)
  if (height !== undefined) el.setAttribute('height', height)
  return el
}
Image.prototype = htmlClasses.get('img').prototype
