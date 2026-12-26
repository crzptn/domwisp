class PopStateEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.state = 'state' in init ? init.state : null
  }
}

class HashChangeEvent extends Event {
  constructor(type, init = {}) {
    super(type, init)
    this.oldURL = init.oldURL || ''
    this.newURL = init.newURL || ''
  }
}

function readHistoryState() {
  const data = host.historyState()
  return data ? decodeGraph(JSON.parse(data)) : null
}

let historyState = readHistoryState()

function historyError(name) {
  const error = new Error(name)
  error.name = name
  return error
}

function updateHistory(state, input, replace) {
  const target = input == null || input === '' ? currentURL : new URL(input, document.baseURI)
  if (target.origin !== currentURL.origin || target.username || target.password) throw historyError('SecurityError')
  const data = JSON.stringify(encodeGraph(state, true))
  const copy = decodeGraph(JSON.parse(data))
  if (!host.updateHistory(target.href, data, replace)) throw historyError('SecurityError')
  currentURL.href = target.href
  historyState = copy
}

const history = {
  get length() { return host.historyLength() },
  get state() { return historyState },
  pushState(state, title, input) { updateHistory(state, input, false) },
  replaceState(state, title, input) { updateHistory(state, input, true) },
  go(delta = 0) {
    const step = Number(delta) | 0
    tasks.push(() => host.traverse(step))
  },
  back() { this.go(-1) },
  forward() { this.go(1) }
}

function restoreHistory() {
  const oldURL = currentURL.href
  const oldHash = currentURL.hash
  currentURL.href = host.currentURL()
  historyState = readHistoryState()
  const newURL = currentURL.href
  const changed = oldHash !== currentURL.hash
  dispatchEvent(new PopStateEvent('popstate', {state: historyState}))
  if (changed) dispatchEvent(new HashChangeEvent('hashchange', {oldURL, newURL}))
}
