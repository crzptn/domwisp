const resizeTargets = new WeakMap()
function queueResize(target) {
  const observers = resizeTargets.get(target)
  if (!observers) return
  for (const observer of observers) observer.schedule()
}
class ResizeObserver {
  constructor(callback) {
    if (typeof callback !== 'function') throw new TypeError('expected callback')
    this.callback = callback
    this.targets = new Map()
  }
  observe(el) {
    if (!(el instanceof Element)) throw new TypeError('expected element')
    if (!resizeTargets.has(el)) resizeTargets.set(el, new Set())
    resizeTargets.get(el).add(this)
    this.targets.set(el, null)
    this.schedule()
  }
  unobserve(el) {
    resizeTargets.get(el)?.delete(this)
    this.targets.delete(el)
  }
  disconnect() {
    for (const el of this.targets.keys()) this.unobserve(el)
  }
  schedule() {
    if (this.queued) return
    this.queued = true
    tasks.push(() => {
      this.queued = false
      const entries = []
      for (const [target, prev] of this.targets) {
        const rect = target.getBoundingClientRect()
        if (prev?.width === rect.width && prev?.height === rect.height) continue
        this.targets.set(target, rect)
        const size = [{inlineSize: rect.width, blockSize: rect.height}]
        entries.push({target, contentRect: rect, contentBoxSize: size, borderBoxSize: size})
      }
      if (entries.length) this.callback(entries, this)
    })
  }
}

class IntersectionObserverEntry {
  constructor(init) { Object.assign(this, init) }
}

class IntersectionObserver {
  constructor(callback, options = {}) {
    if (typeof callback !== 'function') throw new TypeError('expected callback')
    this.callback = callback
    this.root = options.root ?? null
    this.rootMargin = options.rootMargin || '0px 0px 0px 0px'
    const values = [].concat(options.threshold ?? 0).map(Number)
    if (values.some(n => !(n >= 0 && n <= 1))) throw new RangeError('invalid threshold')
    this.thresholds = values.length ? values.sort((a, b) => a - b) : [0]
    this.targets = new Map()
    this.observer = new MutationObserver(() => this.schedule())
  }
  observe(el) {
    if (!(el instanceof Element)) throw new TypeError('expected element')
    if (this.targets.has(el)) return
    if (!this.targets.size) this.observer.observe(document, {
      subtree: true, childList: true, attributeFilter: ['style', 'hidden']
    })
    this.targets.set(el, null)
    this.schedule()
  }
  unobserve(el) {
    this.targets.delete(el)
    if (!this.targets.size) this.disconnect()
  }
  disconnect() {
    this.targets.clear()
    this.observer.disconnect()
  }
  takeRecords() { return [] }
  schedule() {
    if (this.queued) return
    this.queued = true
    tasks.push(() => {
      this.queued = false
      const entries = []
      const root = this.root || document
      const rootBounds = root === document ? new DOMRect(0, 0, host.width, host.height) : root.getBoundingClientRect()
      for (const [target, previous] of this.targets) {
        let visible = target.isConnected && root.contains(target)
        for (let el = target; visible && el; el = el.parentElement) visible = !el.hidden && el.style.display !== 'none'
        if (previous === visible) continue
        this.targets.set(target, visible)
        const rect = target.getBoundingClientRect()
        entries.push(new IntersectionObserverEntry({
          target, time: host.now(), isIntersecting: visible, intersectionRatio: visible ? 1 : 0,
          boundingClientRect: rect, rootBounds, intersectionRect: visible ? rect : new DOMRect()
        }))
      }
      if (entries.length) this.callback(entries, this)
    })
  }
}
