const objects = new Map(), ids = new WeakMap()
const detachedOwners = new WeakMap()

function ownedBy(node, doc) {
  if (doc === document) detachedOwners.delete(node)
  else detachedOwners.set(node, doc)
  return node
}

function wrap(id) {
  if (!id) return null
  if (!objects.has(id)) {
    const type = host.nodeType(id)
    const proto = (type === 1 ? elementClass(id) : nodeClasses[type]).prototype
    const node = Object.create(proto)
    objects.set(id, node)
    ids.set(node, id)
  }
  return objects.get(id)
}

function nodeID(node) {
  const id = ids.get(node)
  if (!id) throw new TypeError('expected a DOM node')
  return id
}

function asNode(value) {
  return ids.has(value) ? value : document.createTextNode(String(value))
}

function elementSibling(node, direction) {
  while (node && node.nodeType !== 1) node = node[direction]
  return node
}

const childLists = new WeakMap(), elementLists = new WeakMap()

function liveList(read, named = false) {
  return new Proxy({}, {
    get(_, key) {
      if (key === 'item') return index => read()[index] ?? null
      if (key === 'namedItem' && named) return name => read().find(el => el.id === name || el.name === name) ?? null
      const current = read()
      const value = current[key]
      return typeof value === 'function' ? value.bind(current) : value
    },
    has(_, key) { return key in read() },
    ownKeys() { return Object.keys(read()) },
    getOwnPropertyDescriptor(_, key) {
      const desc = Object.getOwnPropertyDescriptor(read(), key)
      if (desc?.enumerable) return desc
    }
  })
}

function liveChildren(node, elements) {
  const lists = elements ? elementLists : childLists
  if (!lists.has(node)) {
    const id = nodeID(node)
    lists.set(node, liveList(() => Array.from(host.children(id, elements), wrap), elements))
  }
  return lists.get(node)
}

class Node extends EventTarget {
  constructor() { throw new TypeError('Illegal constructor') }
  get nodeType() { return host.nodeType(nodeID(this)) }
  get nodeName() {
    switch (this.nodeType) {
      case 1: return this.tagName
      case 3: return '#text'
      case 8: return '#comment'
      case 9: return '#document'
      case 10: return host.tag(nodeID(this))
      case 11: return '#document-fragment'
    }
  }
  get ownerDocument() {
    if (this instanceof Document) return null
    const root = this.getRootNode()
    return root instanceof Document ? root : detachedOwners.get(root) || document
  }
  get parentNode() { return wrap(host.parent(nodeID(this))) }
  get parentElement() { const p = this.parentNode; return p instanceof Element ? p : null }
  get firstChild() { return wrap(host.first(nodeID(this))) }
  get lastChild() { return wrap(host.last(nodeID(this))) }
  get previousSibling() { return wrap(host.previous(nodeID(this))) }
  get nextSibling() { return wrap(host.next(nodeID(this))) }
  get previousElementSibling() { return elementSibling(this.previousSibling, 'previousSibling') }
  get nextElementSibling() { return elementSibling(this.nextSibling, 'nextSibling') }
  get childNodes() { return liveChildren(this, false) }
  get nodeValue() { return null }
  set nodeValue(value) {}
  get textContent() { return this.nodeType === 9 || this.nodeType === 10 ? null : host.text(nodeID(this)) }
  set textContent(value) { replaceContents(this, () => host.setText(nodeID(this), String(value ?? ''))) }
  hasChildNodes() { return this.firstChild !== null }
  cloneNode(deep = false) {
    if (this instanceof ShadowRoot || this instanceof Document) throw new DOMException('Cannot clone this node', 'NotSupportedError')
    const copy = wrap(host.clone(nodeID(this)))
    if (attributeNamespaces.has(this)) {
      for (const [ns, names] of attributeNamespaces.get(this)) {
        for (const name of names.values()) setQualifiedName(copy, ns, name)
      }
    }
    if (deep) {
      for (let child = this.firstChild; child; child = child.nextSibling) copy.appendChild(child.cloneNode(true))
    }
    return ownedBy(copy, this.ownerDocument)
  }
  contains(node) {
    for (let cur = node; cur; cur = cur.parentNode) if (cur === this) return true
    return false
  }
  getRootNode(options = {}) {
    let root = this
    while (root.parentNode) root = root.parentNode
    return options.composed && root instanceof ShadowRoot ? root.host.getRootNode(options) : root
  }
  get isConnected() { return this.getRootNode({composed: true}) === document }
  insertBefore(node, before) {
    if (node instanceof Document) throw new DOMException('Cannot insert a document', 'HierarchyRequestError')
    const ref = before == null ? 0 : nodeID(before)
    const id = nodeID(node)
    if (!observing && !definitions.size) {
      host.insert(nodeID(this), id, ref)
      return node
    }
    const addedNodes = node instanceof DocumentFragment ? [...node.childNodes] : [node]
    const parent = node instanceof DocumentFragment ? node : node.parentNode
    const oldDoc = definitions.size && node.ownerDocument
    const connected = definitions.size && node.isConnected
    const previousSibling = addedNodes[0]?.previousSibling
    const nextSibling = addedNodes[addedNodes.length - 1]?.nextSibling
    host.insert(nodeID(this), id, ref)
    if (!addedNodes.length || node === before) return node
    if (parent) mutation(parent, 'childList', {removedNodes: addedNodes, previousSibling, nextSibling})
    mutation(this, 'childList', {addedNodes, previousSibling: addedNodes[0].previousSibling, nextSibling: before ?? null})
    if (definitions.size) for (const child of addedNodes) connectTree(child, oldDoc, connected)
    return node
  }
  appendChild(node) { return this.insertBefore(node, null) }
  removeChild(node) {
    const connected = definitions.size && node.isConnected
    const change = observing && {removedNodes: [node], previousSibling: node.previousSibling, nextSibling: node.nextSibling}
    host.remove(nodeID(this), nodeID(node))
    ownedBy(node, this instanceof Document ? this : this.ownerDocument)
    if (change) mutation(this, 'childList', change)
    if (connected) disconnectTree(node)
    return node
  }
  replaceChild(node, old) {
    this.insertBefore(node, old)
    if (old !== node) this.removeChild(old)
    return old
  }
  remove() { this.parentNode?.removeChild(this) }
}

for (const target of [Node, Node.prototype]) {
  Object.assign(target, {ELEMENT_NODE: 1, TEXT_NODE: 3, COMMENT_NODE: 8, DOCUMENT_NODE: 9,
    DOCUMENT_TYPE_NODE: 10, DOCUMENT_FRAGMENT_NODE: 11})
}

class CharacterData extends Node {
  get data() { return this.textContent }
  set data(value) { this.textContent = String(value) }
  get nodeValue() { return this.data }
  set nodeValue(value) { this.textContent = value }
  get length() { return this.data.length }
}

class Text extends CharacterData {
  constructor(data = '') { return wrap(host.createText(String(data))) }
}
class Comment extends CharacterData {
  constructor(data = '') { return wrap(host.createComment(String(data))) }
}

class ParentNode extends Node {
  get children() { return liveChildren(this, true) }
  get childElementCount() { return this.children.length }
  get firstElementChild() { return elementSibling(this.firstChild, 'nextSibling') }
  get lastElementChild() { return elementSibling(this.lastChild, 'previousSibling') }
  append(...values) {
    for (const value of values) this.appendChild(asNode(value))
  }
  prepend(...values) {
    for (const value of values.reverse()) this.insertBefore(asNode(value), this.firstChild)
  }
  replaceChildren(...values) {
    const nodes = values.map(asNode)
    if (nodes.some(node => node.contains(this) || node === document)) throw new TypeError('invalid node hierarchy')
    while (this.firstChild) this.removeChild(this.firstChild)
    this.append(...nodes)
  }
  querySelectorAll(selector) {
    const text = String(selector).trim()
    if (/^:focus(?:-visible|-within)?$/.test(text)) {
      const matches = []
      for (let el = active; el && el !== this && this.contains(el); el = el.parentElement) {
        if (matchesFocus(el, text)) matches.unshift(el)
      }
      return matches
    }
    const child = /^:scope\s*>\s*([^>+~,\s]+)$/.exec(text)
    if (child) return this.children.filter(el => el.matches(child[1]))
    return Array.from(host.query(nodeID(this), text), wrap)
  }
  querySelector(s) { return this.querySelectorAll(s)[0] || null }
  getElementsByTagName(name) {
    name = String(name)
    const lower = name.toLowerCase()
    return liveList(() => {
      const xml = (this.ownerDocument || this) instanceof XMLDocument
      return this.querySelectorAll('*').filter(el => name === '*' ||
        el.localName === (!xml && el.namespaceURI === htmlNS ? lower : name))
    }, true)
  }
  getElementsByTagNameNS(namespace, name) {
    const ns = namespace || null
    return liveList(() => this.querySelectorAll('*').filter(el =>
      (ns === '*' || el.namespaceURI === ns) && (name === '*' || el.localName === name)), true)
  }
  getElementsByClassName(names) {
    const tokens = String(names).trim().split(/\s+/)
    return liveList(() => this.querySelectorAll('*').filter(el => tokens.every(name => el.classList.contains(name))), true)
  }
}

class DocumentFragment extends ParentNode {
  constructor() { return wrap(host.createFragment()) }
}

class Document extends ParentNode {
  get nodeType() { return Node.DOCUMENT_NODE }
  get implementation() { return implementation }
  get body() { return this.querySelector('body') }
  get head() { return this.querySelector('head') }
  get documentElement() { return this.firstElementChild }
  get title() { return this.querySelector('title')?.textContent || '' }
  set title(value) {
    const el = this.querySelector('title') || this.head.appendChild(this.createElement('title'))
    el.textContent = value
  }
  importNode(node, deep) { return ownedBy(node.cloneNode(deep), this) }
  adoptNode(node) {
    nodeID(node)
    if (node instanceof Document || node instanceof ShadowRoot) throw new DOMException('Invalid node', 'NotSupportedError')
    const oldDoc = node.ownerDocument
    node.remove()
    ownedBy(node, this)
    if (oldDoc !== this) customTree(node, el => react(el, 'adoptedCallback', oldDoc, this))
    return node
  }
  createElement(name) {
    const el = ownedBy(wrap(host.create(String(name), '')), this)
    return definitions.size ? upgradeElement(el) : el
  }
  createElementNS(namespace, name) {
    const ns = namespace === htmlNS ? '' : namespace === svgNS ? 'svg' : namespace === mathNS ? 'math' : namespace || 'null'
    const el = ownedBy(wrap(host.create(String(name), ns)), this)
    return definitions.size ? upgradeElement(el) : el
  }
  createTextNode(text) { return ownedBy(new Text(text), this) }
  createComment(text) { return ownedBy(new Comment(text), this) }
  createDocumentFragment() { return ownedBy(new DocumentFragment(), this) }
  createRange() {
    const range = new Range()
    range.startContainer = range.endContainer = this
    return range
  }
  getSelection() { return this === document ? selection : null }
  getElementById(id) { return wrap(host.byID(nodeID(this), String(id))) }
  get defaultView() { return this === document ? globalThis : null }
}

const implementation = {
  createHTMLDocument(title) {
    const doc = Object.setPrototypeOf(document.createDocumentFragment(), Document.prototype)
    const html = doc.createElement('html')
    html.append(doc.createElement('head'), doc.createElement('body'))
    doc.appendChild(html)
    if (title !== undefined) doc.title = title
    return doc
  }
}

Node.prototype.before = function(...values) {
  const parent = this.parentNode
  if (parent) for (const value of values) parent.insertBefore(asNode(value), this)
}
Node.prototype.after = function(...values) {
  const parent = this.parentNode, next = this.nextSibling
  if (parent) for (const value of values) parent.insertBefore(asNode(value), next)
}
Node.prototype.replaceWith = function(...values) {
  this.before(...values)
  if (!values.includes(this)) this.remove()
}

for (const target of [Node, Node.prototype]) {
  Object.assign(target, {DOCUMENT_POSITION_DISCONNECTED: 1, DOCUMENT_POSITION_PRECEDING: 2,
    DOCUMENT_POSITION_FOLLOWING: 4, DOCUMENT_POSITION_CONTAINS: 8, DOCUMENT_POSITION_CONTAINED_BY: 16,
    DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC: 32})
}
Node.prototype.compareDocumentPosition = function(other) {
  if (this === other) return 0
  if (this.contains(other)) return 4 | 16
  if (other.contains(this)) return 2 | 8
  if (this.getRootNode() !== other.getRootNode()) return 1 | 32 | (nodeID(this) < nodeID(other) ? 4 : 2)
  let a = this, b = other
  while (!a.parentNode.contains(b)) a = a.parentNode
  while (b.parentNode !== a.parentNode) b = b.parentNode
  for (let n = a.nextSibling; n; n = n.nextSibling) if (n === b) return 4
  return 2
}

const shadowRoots = new WeakMap()
class ShadowRoot extends DocumentFragment {
  get innerHTML() { return host.markup(nodeID(this)) }
  set innerHTML(value) { replaceContents(this, () => host.setMarkup(nodeID(this), String(value), 'replace')) }
  getElementById(id) { return this.querySelector('#' + CSS.escape(id)) }
}
