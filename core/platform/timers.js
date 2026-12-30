const tasks = []
const enqueueMicrotask = Promise.prototype.then.bind(Promise.resolve())

function queueMicrotask(fn) {
  if (typeof fn !== 'function') throw new TypeError('expected a function')
  enqueueMicrotask(() => {
    try { fn() } catch (error) { reportError(error) }
  })
}

function schedule(fn, ms, repeat, args) {
  if (typeof fn !== 'function') throw new TypeError('expected a function')
  return host.setTimer(() => fn.apply(globalThis, args), Number(ms) || 0, repeat)
}

function setTimeout(fn, ms, ...args) { return schedule(fn, ms, false, args) }
function setInterval(fn, ms, ...args) { return schedule(fn, ms, true, args) }
function clearTimeout(id) { host.clearTimer(Number(id)) }
