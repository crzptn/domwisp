const noop = () => {}
Object.assign(globalThis, {
  window: globalThis, self: globalThis, document, Event, EventTarget, Element, KeyboardEvent,
  navigator: Object.freeze({
    userAgent: host.userAgent, platform: host.platform, cookieEnabled: host.cookieEnabled,
    language: host.language, languages: Object.freeze(Array.from(host.languages))
  }),
  screen, matchMedia, MediaQueryList, devicePixelRatio: host.devicePixelRatio,
  innerWidth: host.width, innerHeight: host.height, outerWidth: host.width, outerHeight: host.height,
  URL, URLSearchParams, origin: location.origin,
  localStorage: storage(false), sessionStorage: storage(true),
  console: {log: noop, debug: noop, warn: noop, error: noop, info: noop},
  addEventListener: EventTarget.prototype.addEventListener.bind(globalThis),
  removeEventListener: EventTarget.prototype.removeEventListener.bind(globalThis),
  dispatchEvent: EventTarget.prototype.dispatchEvent.bind(globalThis),
  setTimeout, clearTimeout, fetch
})

function dispatch(op, ref, arg) {
  if (op === 'wait') return advanceTimer(arg)
  const target = wrap(ref)
  if (target) target.focus()
  if (op === 'click') target.click()
  if (op === 'fill' || op === 'select') changed(target)
  if (op === 'press') press(arg)
  if (op === 'open') {
    document.readyState = 'interactive'
    document.dispatchEvent(new Event('DOMContentLoaded'))
    document.readyState = 'complete'
    dispatchEvent(new Event('load'))
  }
}
