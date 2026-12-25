const noop = () => {}
Object.assign(globalThis, {
  window: globalThis, self: globalThis, document, Event, EventTarget, Element, KeyboardEvent,
  navigator: {language: 'en-US', languages: ['en-US', 'en'], userAgent: 'domwisp/0.1'},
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
