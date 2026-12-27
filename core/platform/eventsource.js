const sourceStates = new WeakMap()

class EventSource extends EventTarget {
  constructor(input, options = {}) {
    super()
    if (!arguments.length) throw new TypeError('expected an EventSource URL')
    const url = URL.parse(input, document.baseURI)
    if (!url) throw new SyntaxError('invalid EventSource URL')
    const state = {url: url.href, withCredentials: !!options?.withCredentials, readyState: 0}
    sourceStates.set(this, state)
    const origin = url.origin
    const receive = (kind, name, data, lastEventId) => {
      if (state.readyState === 2) return
      if (kind === 'message') {
        this.dispatchEvent(new MessageEvent(name, {data, lastEventId, origin}))
      } else if (kind === 'open') {
        state.readyState = 1
        this.dispatchEvent(new Event('open'))
      } else {
        state.readyState = kind === 'retry' ? 0 : 2
        this.dispatchEvent(new Event('error'))
      }
    }
    state.id = host.openSource(state.url, receive)
    if (!state.id) tasks.push(() => receive('error'))
  }
  get url() { return sourceStates.get(this).url }
  get withCredentials() { return sourceStates.get(this).withCredentials }
  get readyState() { return sourceStates.get(this).readyState }
  close() {
    const state = sourceStates.get(this)
    if (state.readyState === 2) return
    state.readyState = 2
    host.closeSource(state.id)
  }
}

for (const target of [EventSource, EventSource.prototype]) {
  Object.assign(target, {CONNECTING: 0, OPEN: 1, CLOSED: 2})
}
