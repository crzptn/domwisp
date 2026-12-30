const noop = () => {}

Object.assign(globalThis, {
  indexedDB, IDBFactory, IDBDatabase, IDBRequest, IDBOpenDBRequest, IDBTransaction, IDBVersionChangeEvent,
  IDBObjectStore, IDBKeyRange, IDBIndex, IDBCursor, IDBCursorWithValue,
  DOMParser, XMLDocument, XMLSerializer, NodeIterator, PromiseRejectionEvent, CustomElementRegistry, customElements,
  window: globalThis, self: globalThis, top: globalThis, parent: globalThis, frameElement: null, document, DOMException, Event, EventTarget, KeyboardEvent, InputEvent,
  CSSStyleSheet, ShadowRoot, MutationObserver, Attr, Selection, Range, ResizeObserver, IntersectionObserver, IntersectionObserverEntry, CSS, Image, DOMRect, getComputedStyle, NodeFilter, TreeWalker, Node, Element, HTMLElement, SVGElement, SVGSVGElement, Document, DocumentFragment, CharacterData, Text, Comment, DOMTokenList,
  navigator: Object.freeze({
    userAgent: host.userAgent, platform: host.platform, cookieEnabled: host.cookieEnabled, onLine: true,
    language: host.language, languages: Object.freeze(Array.from(host.languages))
  }),
  screen, matchMedia, MediaQueryList, devicePixelRatio: host.devicePixelRatio,
  innerWidth: host.width, innerHeight: host.height, outerWidth: host.width, outerHeight: host.height,
  history, structuredClone, PopStateEvent, HashChangeEvent,
  WebSocket, EventSource, MessageChannel, MessagePort, ErrorEvent, reportError, MessageEvent, CloseEvent,
  atob, btoa, Headers, Request, Response, TextEncoder, TextDecoder, TextDecoderStream, TextEncoderStream,
  Blob, File, FileList, FormData, XMLHttpRequest, ProgressEvent,
  URL, URLSearchParams, origin: location.origin,
  localStorage: storage(false), sessionStorage: storage(true),
  console: {log: noop, debug: noop, warn: noop, error: noop, info: noop, group: noop, groupCollapsed: noop, groupEnd: noop},
  addEventListener: EventTarget.prototype.addEventListener.bind(globalThis),
  removeEventListener: EventTarget.prototype.removeEventListener.bind(globalThis),
  dispatchEvent: EventTarget.prototype.dispatchEvent.bind(globalThis),
  queueMicrotask, setTimeout, clearTimeout, setInterval, clearInterval: clearTimeout,
  requestAnimationFrame, cancelAnimationFrame, Animation, KeyframeEffect,
  crypto, performance, PerformanceObserver, PerformanceEntry, PerformanceMark, PerformanceMeasure, CSSStyleDeclaration, AbortController, AbortSignal, fetch
})

function dispatch(op, ref, arg, amount, column) {
  if (op === 'exception') return notifyError(ref, arg, amount, column)
  if (op === 'unhandledrejection' || op === 'rejectionhandled') {
    const unhandled = op === 'unhandledrejection'
    if (unhandled) rejectedPromises.add(ref)
    else if (!rejectedPromises.delete(ref)) return
    return globalThis.dispatchEvent(new PromiseRejectionEvent(op, {promise: ref, reason: arg, cancelable: unhandled}))
  }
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
  if (op === 'click' || op === 'fill' || op === 'press') keyboardFocus = op !== 'click'
  if (target) target.focus()
  if (op === 'click') target.click()
  if (op === "fill" && target.isContentEditable) fillEditor(target, arg)
  else if (op === "fill" || op === "select") changed(target)
  if (op === 'press') press(arg)
  if (op === 'open') {
    document.dispatchEvent(new Event('DOMContentLoaded'))
    document.readyState = 'complete'
    dispatchEvent(new Event('load'))
  }
}
