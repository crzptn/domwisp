const mutationTargets = new WeakMap()
let observing = 0
const pendingObservers = new Set()

function notifyObservers() {
  const observers = [...pendingObservers]
  pendingObservers.clear()
  for (const observer of observers) {
    const records = observer.takeRecords()
    if (!records.length) continue
    try { observer.callback(records, observer) } catch (error) { reportError(error) }
  }
}

class MutationObserver {
  constructor(callback) {
    if (typeof callback !== 'function') throw new TypeError('expected a callback')
    this.callback = callback
    this.targets = new Set()
    this.records = []
  }
  observe(target, options = {}) {
    nodeID(target)
    const opts = {...options}
    opts.attributes ??= !!(opts.attributeFilter || opts.attributeOldValue)
    opts.characterData ??= !!opts.characterDataOldValue
    if (!opts.childList && !opts.attributes && !opts.characterData) throw new TypeError('expected mutation types')
    if (!mutationTargets.has(target)) mutationTargets.set(target, new Map())
    if (!this.targets.has(target)) observing++
    this.targets.add(target)
    mutationTargets.get(target).set(this, opts)
  }
  disconnect() {
    for (const target of this.targets) mutationTargets.get(target).delete(this)
    observing -= this.targets.size
    this.targets.clear()
    this.records.length = 0
  }
  takeRecords() { return this.records.splice(0) }
  enqueue(record) {
    this.records.push(record)
    if (!pendingObservers.size) queueMicrotask(notifyObservers)
    pendingObservers.add(this)
  }
}

function mutation(target, type, change) {
  if (!observing) return
  const notified = new Set()
  for (let node = target; node; node = node.parentNode) {
    const registrations = mutationTargets.get(node)
    if (!registrations) continue
    for (const [observer, opts] of registrations) {
      if (notified.has(observer) || !opts[type] || (node !== target && !opts.subtree)) continue
      if (type === 'attributes' && opts.attributeFilter && !opts.attributeFilter.includes(change.attributeName)) continue
      const record = {target, type, addedNodes: [], removedNodes: [], attributeName: null, attributeNamespace: null,
        nextSibling: null, previousSibling: null, oldValue: null, ...change}
      if (type === 'attributes' ? !opts.attributeOldValue : !opts.characterDataOldValue) record.oldValue = null
      observer.enqueue(record)
      notified.add(observer)
    }
  }
}

function replaceContents(target, write) {
  if (!observing && !definitions.size) return write()
  if (target instanceof CharacterData) {
    const oldValue = target.data
    write()
    mutation(target, 'characterData', {oldValue})
  } else {
    const removedNodes = [...target.childNodes]
    const connected = definitions.size && target.isConnected
    write()
    const addedNodes = [...target.childNodes]
    if (removedNodes.length || addedNodes.length) mutation(target, 'childList', {removedNodes, addedNodes})
    if (connected) for (const node of removedNodes) disconnectTree(node)
    if (definitions.size) for (const node of addedNodes) connectTree(node)
  }
}
