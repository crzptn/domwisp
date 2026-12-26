const signalStates = new WeakMap()

class AbortSignal extends EventTarget {
  constructor() {
    super()
    signalStates.set(this, {aborted: false, reason: undefined, cancel: new Set()})
  }
  get aborted() { return signalStates.get(this).aborted }
  get reason() { return signalStates.get(this).reason }
  throwIfAborted() { if (this.aborted) throw this.reason }
  static abort(reason) {
    const controller = new AbortController()
    controller.abort(reason)
    return controller.signal
  }
}

class AbortController {
  constructor() { Object.defineProperty(this, 'signal', {value: new AbortSignal()}) }
  abort(reason) {
    const state = signalStates.get(this.signal)
    if (state.aborted) return
    state.aborted = true
    state.reason = reason === undefined ? Object.assign(new Error('Request aborted'), {name: 'AbortError'}) : reason
    for (const cancel of state.cancel) cancel(state.reason)
    state.cancel.clear()
    this.signal.dispatchEvent(new Event('abort'))
  }
}
