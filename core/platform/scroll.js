const scrollPositions = new WeakMap()
function scrollPosition(target) {
  if (target !== globalThis && (target === document || target === document.documentElement || target === document.body)) {
    target = globalThis
  }
  if (!scrollPositions.has(target)) {
    scrollPositions.set(target, {x: 0, y: 0, maxX: host.width, maxY: host.height})
  }
  return scrollPositions.get(target)
}

const viewport = scrollPosition(globalThis)

function contentSize(target, pos) {
  return host.scrollContent(ids.get(pos === viewport ? document : target))
}

// Reaching the edge records the content before scroll handlers run. A new
// batch adds one virtual viewport, independent of the requested distance.
function scrollLimit(target, pos) {
  if (pos.edgeSize !== undefined && contentSize(target, pos) > pos.edgeSize) {
    pos.maxY += host.height
    pos.edgeSize = undefined
  }
  return pos.maxY
}

function moveScroll(target, left, top, relative) {
  const pos = scrollPosition(target)
  if (left && typeof left === 'object') {
    top = left.top
    left = left.left
  }
  function coordinate(value, current) {
    if (value === undefined) return current
    const n = Number(value)
    return Math.max(0, Math.min(Number.MAX_SAFE_INTEGER, (relative ? current : 0) + (Number.isFinite(n) ? n : 0)))
  }
  const x = coordinate(left, pos.x)
  const limit = scrollLimit(target, pos)
  const y = Math.min(limit, coordinate(top, pos.y))
  if (x === pos.x && y === pos.y) return false
  if (y === limit && y !== pos.y) pos.edgeSize = contentSize(target, pos)
  pos.x = x
  pos.y = y
  pos.maxX = Math.max(x, pos.maxX)
  if (pos === viewport) host.scrolled(x, y)
  if (pos.pending) return true
  pos.pending = true
  tasks.push(() => {
    pos.pending = false
    if (pos === viewport) document.dispatchEvent(new Event('scroll', {bubbles: true}))
    else target.dispatchEvent(new Event('scroll'))
  })
  return true
}

function scrollAction(target, direction, amount) {
  const pos = scrollPosition(target)
  switch (direction) {
    case 'top': return moveScroll(target, pos.x, 0, false)
    case 'bottom': return moveScroll(target, pos.x, Number.MAX_SAFE_INTEGER, false)
    case 'left': return moveScroll(target, -(amount || host.width), 0, true)
    case 'right': return moveScroll(target, amount || host.width, 0, true)
    case 'up': return moveScroll(target, 0, -(amount || host.height), true)
    default: return moveScroll(target, 0, amount || host.height, true)
  }
}

Object.defineProperties(globalThis, {
  scrollX: {get: () => viewport.x},
  scrollY: {get: () => viewport.y},
  pageXOffset: {get: () => viewport.x},
  pageYOffset: {get: () => viewport.y}
})
globalThis.scroll = globalThis.scrollTo = (x, y) => { moveScroll(globalThis, x, y, false) }
globalThis.scrollBy = (x, y) => { moveScroll(globalThis, x, y, true) }
Object.defineProperty(document, 'scrollingElement', {get: () => document.documentElement})
Object.defineProperties(Element.prototype, {
  scrollTop: {
    get() { return scrollPosition(this).y },
    set(y) { moveScroll(this, undefined, y, false) }
  },
  scrollLeft: {
    get() { return scrollPosition(this).x },
    set(x) { moveScroll(this, x, undefined, false) }
  },
  scrollHeight: {get() {
    const pos = scrollPosition(this)
    return scrollLimit(this, pos) + (pos === viewport ? host.height : this.clientHeight)
  }},
  scrollWidth: {get() {
    const pos = scrollPosition(this)
    return pos.maxX + (pos === viewport ? host.width : this.clientWidth)
  }},
  offsetHeight: {get() { return this.scrollHeight }},
  offsetWidth: {get() { return this.scrollWidth }}
})
Element.prototype.scroll = Element.prototype.scrollTo = function(x, y) { moveScroll(this, x, y, false) }
Element.prototype.scrollBy = function(x, y) { moveScroll(this, x, y, true) }

Element.prototype.scrollIntoView = function(options = {}) {
  if (!this.isConnected) return
  const block = options === false ? 'end' : options?.block ?? 'start'
  if (!['start', 'end', 'center', 'nearest'].includes(block)) throw new TypeError('invalid scroll alignment')
  let item = this
  for (let parent = item.parentElement; parent; item = parent, parent = parent.parentElement) {
    if (item.hidden || item.style.display === 'none') return
    const page = parent === document.body || parent === document.documentElement
    if (!page && !scrollPositions.has(parent) && !/^(auto|scroll|hidden)$/.test(parent.style.overflowY || parent.style.overflow)) continue
    const target = page ? globalThis : parent
    const pos = scrollPosition(target)
    const max = scrollLimit(target, pos)
    // Distribute siblings over the virtual scroll range in document order.
    const children = parent.children
    const count = children.length
    const fraction = count > 1 ? children.indexOf(item) / (count - 1) : block === 'end' ? 1 : 0
    const y = Math.round(max * fraction)
    if (block !== 'nearest' || Math.abs(y - pos.y) >= (parent.clientHeight || host.height)) {
      moveScroll(target, undefined, y, false)
    }
    return
  }
}
