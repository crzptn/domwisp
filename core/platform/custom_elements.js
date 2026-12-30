const definitions = new Map(), definedConstructors = new Map(), waitingForDefinition = new Map()
const customState = new WeakMap()
let hasShadowRoots = false
const reservedNames = new Set(['annotation-xml', 'color-profile', 'font-face', 'font-face-src',
  'font-face-uri', 'font-face-format', 'font-face-name', 'missing-glyph'])

function checkCustomName(name) {
  if (!/^[a-z][a-z0-9._-]*-[a-z0-9._-]*$/.test(name) || reservedNames.has(name)) {
    throw new DOMException('Invalid custom element name', 'SyntaxError')
  }
}

// During an upgrade, super() must return the node already in the tree.
function constructElement(ctor) {
  const def = definedConstructors.get(ctor)
  if (!def) throw new TypeError('Illegal constructor')
  if (def.stack.length) {
    const index = def.stack.length - 1
    const node = def.stack[index]
    if (!node) throw new DOMException('Already constructed', 'InvalidStateError')
    def.stack[index] = null
    return node
  }
  const el = wrap(host.create(def.name, ''))
  Object.setPrototypeOf(el, ctor.prototype)
  customState.set(el, def)
  return el
}

function react(el, name, ...args) {
  const callback = customState.get(el)?.[name]
  if (callback) {
    try { callback.apply(el, args) } catch (error) { reportError(error) }
  }
}

function attributeChanged(el, name, oldValue, value) {
  if (customState.get(el)?.attributes.has(name)) react(el, 'attributeChangedCallback', name, oldValue, value, null)
}

function upgradeElement(el) {
  if (!(el instanceof HTMLElement) || customState.has(el) || el.ownerDocument !== document) return el
  const def = definitions.get(el.localName)
  if (!def) return el
  customState.set(el, null)
  const attributes = el.getAttributeNames().filter(k => def.attributes.has(k)).map(k => [k, el.getAttribute(k)])
  def.stack.push(el)
  try {
    Object.setPrototypeOf(el, def.ctor.prototype)
    if (new def.ctor() !== el) throw new TypeError('Custom element constructor returned another object')
  } catch (error) {
    reportError(error)
    return el
  } finally {
    def.stack.pop()
  }
  customState.set(el, def)
  for (const [name, value] of attributes) attributeChanged(el, name, null, value)
  if (el.isConnected) react(el, 'connectedCallback')
  return el
}

function customTree(root, visit) {
  if (!definitions.size || root instanceof CharacterData) return
  const stack = [root]
  while (stack.length) {
    const node = stack.pop()
    for (let child = node.lastElementChild; child; child = child.previousElementSibling) stack.push(child)
    const shadow = shadowRoots.get(node)
    if (shadow) stack.push(shadow)
    if (node instanceof HTMLElement && definitions.has(node.localName)) visit(node)
  }
}

function connectTree(root, oldDoc, wasConnected = false) {
  customTree(root, el => {
    if (!customState.has(el)) return upgradeElement(el)
    if (wasConnected) react(el, 'disconnectedCallback')
    if (oldDoc && oldDoc !== el.ownerDocument) react(el, 'adoptedCallback', oldDoc, el.ownerDocument)
    if (el.isConnected) react(el, 'connectedCallback')
  })
}

function disconnectTree(root) {
  customTree(root, el => react(el, 'disconnectedCallback'))
}

class CustomElementRegistry {
  define(name, ctor, options = {}) {
    name = String(name)
    checkCustomName(name)
    if (typeof ctor !== 'function' || !ctor.prototype) throw new TypeError('Expected constructor')
    if (options.extends || definitions.has(name) || definedConstructors.has(ctor)) {
      throw new DOMException('Unsupported or duplicate definition', 'NotSupportedError')
    }
    const def = {name, ctor, stack: [], attributes: new Set()}
    for (const key of ['connectedCallback', 'disconnectedCallback', 'adoptedCallback', 'attributeChangedCallback']) {
      const fn = ctor.prototype[key]
      if (fn !== undefined && typeof fn !== 'function') throw new TypeError('Expected callback')
      def[key] = fn
    }
    if (def.attributeChangedCallback) def.attributes = new Set(Array.from(ctor.observedAttributes || [], String))
    definitions.set(name, def)
    definedConstructors.set(ctor, def)
    if (hasShadowRoots) this.upgrade(document)
    else for (const node of document.querySelectorAll(CSS.escape(name))) upgradeElement(node)
    waitingForDefinition.get(name)?.resolve(ctor)
    waitingForDefinition.delete(name)
  }
  get(name) { return definitions.get(String(name))?.ctor }
  getName(ctor) { return definedConstructors.get(ctor)?.name ?? null }
  whenDefined(name) {
    name = String(name)
    try { checkCustomName(name) } catch (err) { return Promise.reject(err) }
    if (definitions.has(name)) return Promise.resolve(this.get(name))
    if (!waitingForDefinition.has(name)) {
      const entry = {}
      entry.promise = new Promise(resolve => { entry.resolve = resolve })
      waitingForDefinition.set(name, entry)
    }
    return waitingForDefinition.get(name).promise
  }
  upgrade(root) {
    nodeID(root)
    customTree(root, upgradeElement)
  }
}
const customElements = new CustomElementRegistry()
