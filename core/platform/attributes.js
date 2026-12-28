const datasets = new WeakMap(), classLists = new WeakMap()
const attributeName = key => 'data-' + key.replace(/[A-Z]/g, c => '-' + c.toLowerCase())

function datasetFor(element) {
  if (datasets.has(element)) return datasets.get(element)
  const valid = key => typeof key === 'string' && !/-[a-z]/.test(key)
  const read = key => valid(key) ? element.getAttribute(attributeName(key)) : null
  const data = new Proxy({}, {
    get(target, key) { return read(key) ?? target[key] },
    has(target, key) { return read(key) !== null || key in target },
    set(target, key, value) {
      if (typeof key === 'symbol') return Reflect.set(target, key, value)
      if (!valid(key)) throw new SyntaxError('invalid dataset key')
      element.setAttribute(attributeName(key), value)
      return true
    },
    deleteProperty(target, key) {
      if (valid(key)) element.removeAttribute(attributeName(key))
      return Reflect.deleteProperty(target, key)
    },
    ownKeys() {
      return element.getAttributeNames().filter(key => key.startsWith('data-'))
        .map(key => key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase()))
    },
    getOwnPropertyDescriptor(_, key) {
      const value = read(key)
      if (value !== null) return {value, writable: true, enumerable: true, configurable: true}
    }
  })
  datasets.set(element, data)
  return data
}

const classOwners = new WeakMap(), relLists = new WeakMap()
function classesFor(element, rel = false) {
  const lists = rel ? relLists : classLists
  if (!lists.has(element)) {
    const list = new Proxy(new DOMTokenList(), {
      get(target, key, receiver) {
        if (typeof key === 'string' && /^(0|[1-9][0-9]*)$/.test(key)) return tokens(receiver)[key]
        return Reflect.get(target, key, receiver)
      }
    })
    classOwners.set(list, {element, prop: rel ? "rel" : "className"})
    lists.set(element, list)
  }
  return lists.get(element)
}

function tokens(list) {
  return [...new Set(list.value.split(/[\t\n\f\r ]+/).filter(Boolean))]
}

function classToken(value) {
  const token = String(value)
  if (!token || /[\t\n\f\r ]/.test(token)) throw new SyntaxError('invalid class token')
  return token
}

class DOMTokenList {
  get value() { const {element, prop} = classOwners.get(this); return element[prop] }
  set value(value) { const {element, prop} = classOwners.get(this); element[prop] = value }
  supports(token) { return classOwners.get(this).prop === 'rel' && token === 'stylesheet' }
  get length() { return tokens(this).length }
  item(index) { return tokens(this)[index] ?? null }
  contains(token) { return tokens(this).includes(String(token)) }
  add(...values) {
    const all = new Set(tokens(this))
    for (const value of values) all.add(classToken(value))
    this.value = [...all].join(' ')
  }
  remove(...values) {
    const remove = new Set(values.map(classToken))
    if (this.value) this.value = tokens(this).filter(token => !remove.has(token)).join(' ')
  }
  toggle(token, force) {
    token = classToken(token)
    const present = this.contains(token)
    const add = force === undefined ? !present : !!force
    if (add !== present) {
      if (add) this.add(token)
      else this.remove(token)
    }
    return add
  }
  replace(oldToken, newToken) {
    oldToken = classToken(oldToken)
    newToken = classToken(newToken)
    const all = tokens(this)
    const i = all.indexOf(oldToken)
    if (i < 0) return false
    all[i] = newToken
    this.value = [...new Set(all)].join(' ')
    return true
  }
  toString() { return this.value }
  entries() { return tokens(this).entries() }
  keys() { return tokens(this).keys() }
  values() { return tokens(this).values() }
  [Symbol.iterator]() { return this.values() }
  forEach(fn, receiver) { tokens(this).forEach((value, i) => fn.call(receiver, value, i, this)) }
}

const attributeLists = new WeakMap()
const attributeNamespaces = new WeakMap()
function qualifiedName(element, ns, localName) {
  if (!ns) return String(localName)
  return attributeNamespaces.get(element)?.get(ns)?.get(String(localName))
}
function setQualifiedName(element, ns, name) {
  if (!attributeNamespaces.has(element)) attributeNamespaces.set(element, new Map())
  const names = attributeNamespaces.get(element)
  if (!names.has(ns)) names.set(ns, new Map())
  const local = name.split(':').pop()
  const old = names.get(ns).get(local)
  if (old && old !== name) element.removeAttribute(old)
  names.get(ns).set(local, name)
}
function attributeKey(element, key) {
  return element instanceof HTMLElement ? String(key).toLowerCase() : String(key)
}
class Attr {
  constructor(owner, name) {
    this.ownerElement = owner
    this.name = name
  }
  get nodeName() { return this.name }
  get localName() { return this.name }
  get nodeType() { return 2 }
  get value() { return this.ownerElement.getAttribute(this.name) ?? '' }
  set value(value) { this.ownerElement.setAttribute(this.name, value) }
  get nodeValue() { return this.value }
  set nodeValue(value) { this.value = value }
}
function attributesFor(element) {
  if (attributeLists.has(element)) return attributeLists.get(element)
  const nodes = new Map()
  const get = key => {
    key = attributeKey(element, key)
    if (!element.hasAttribute(key)) return null
    if (!nodes.has(key)) nodes.set(key, new Attr(element, key))
    return nodes.get(key)
  }
  const list = liveList(() => element.getAttributeNames().map(get))
  const attrs = new Proxy(list, {
    get(target, key) {
      if (key === 'getNamedItem') return get
      if (typeof key === 'string' && !(key in target)) return get(key) ?? undefined
      return target[key]
    }
  })
  attributeLists.set(element, attrs)
  return attrs
}
