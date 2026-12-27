const noop = () => {}
Object.assign(globalThis, {
  window: globalThis, self: globalThis, document, Event, EventTarget, Element, KeyboardEvent,
  navigator: Object.freeze({
    userAgent: host.userAgent, platform: host.platform, cookieEnabled: host.cookieEnabled,
    language: host.language, languages: Object.freeze(Array.from(host.languages))
  }),
  screen, matchMedia, MediaQueryList, devicePixelRatio: host.devicePixelRatio,
  innerWidth: host.width, innerHeight: host.height, outerWidth: host.width, outerHeight: host.height,
  history, structuredClone, PopStateEvent, HashChangeEvent,
  WebSocket, EventSource, MessageEvent, CloseEvent,
  Blob, File, FileList, FormData, XMLHttpRequest, ProgressEvent,
  URL, URLSearchParams, origin: location.origin,
  localStorage: storage(false), sessionStorage: storage(true),
  console: {log: noop, debug: noop, warn: noop, error: noop, info: noop},
  addEventListener: EventTarget.prototype.addEventListener.bind(globalThis),
  removeEventListener: EventTarget.prototype.removeEventListener.bind(globalThis),
  dispatchEvent: EventTarget.prototype.dispatchEvent.bind(globalThis),
  queueMicrotask, setTimeout, clearTimeout, setInterval, clearInterval: clearTimeout,
  requestAnimationFrame, cancelAnimationFrame: clearTimeout,
  performance: {now: () => host.now()}, AbortController, AbortSignal, fetch
})

function dispatch(op, ref, arg, amount) {
  if (op === 'task') {
    if (!tasks.length) return false
    tasks.shift()()
    return true
  }
  if (op === 'popstate') return restoreHistory()
  if (op === 'interactive') {
    document.readyState = 'interactive'
    return
  }
  const target = wrap(ref)
  if (op === 'script') return target.dispatchEvent(new Event(arg))
  if (op === 'upload') return uploadFiles(target, arg)
  if (op === 'scroll') return scrollAction(target || globalThis, arg, amount)
  if (target) target.focus()
  if (op === 'click') target.click()
  if (op === 'fill' || op === 'select') changed(target)
  if (op === 'press') press(arg)
  if (op === 'open') {
    document.dispatchEvent(new Event('DOMContentLoaded'))
    document.readyState = 'complete'
    dispatchEvent(new Event('load'))
  }
}
