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
  const y = coordinate(top, pos.y)
  if (x === pos.x && y === pos.y) return
  pos.x = x
  pos.y = y
  pos.maxX = Math.max(x, pos.maxX)
  pos.maxY = Math.max(y, pos.maxY)
  if (pos === viewport) host.scrolled(x, y)
  if (pos.pending) return
  pos.pending = true
  tasks.push(() => {
    pos.pending = false
    if (pos === viewport) document.dispatchEvent(new Event('scroll', {bubbles: true}))
    else target.dispatchEvent(new Event('scroll'))
  })
}

function scrollAction(target, direction, amount) {
  const pos = scrollPosition(target)
  switch (direction) {
    case 'top': return moveScroll(target, pos.x, 0, false)
    case 'bottom': return moveScroll(target, pos.x, Math.max(pos.maxY, pos.y + host.height), false)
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
globalThis.scroll = globalThis.scrollTo = (x, y) => moveScroll(globalThis, x, y, false)
globalThis.scrollBy = (x, y) => moveScroll(globalThis, x, y, true)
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
    return pos.maxY + (pos === viewport ? host.height : this.clientHeight)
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
