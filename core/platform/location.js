const currentURL = new URL(url)
function navigateLocation(value, replace = false) {
  const raw = String(value)
  if (raw.includes('#') || (currentURL.hash && raw === currentURL.href.split('#')[0])) {
    const target = new URL(raw, currentURL.href)
    const oldURL = currentURL.href
    if (target.href.split('#')[0] === oldURL.split('#')[0]) {
      if (target.href !== oldURL) {
        updateHistory(null, target.href, replace)
        tasks.push(() => dispatchEvent(new HashChangeEvent('hashchange', {oldURL, newURL: target.href})))
      }
      return
    }
  }
  host.navigate(raw, replace)
}

const location = {
  get href() { return currentURL.href },
  set href(v) { navigateLocation(v) },
  get origin() { return currentURL.origin },
  assign(v) { navigateLocation(v) },
  replace(v) { navigateLocation(v, true) },
  reload() { history.go(0) },
  toString() { return currentURL.href }
}
for (const key of ['protocol', 'host', 'hostname', 'port', 'pathname', 'search', 'hash']) {
  Object.defineProperty(location, key, {
    get() { return currentURL[key] },
    set(value) {
      const target = new URL(currentURL.href)
      target[key] = value
      navigateLocation(target.href)
    }
  })
}
for (const obj of [globalThis, document]) {
  Object.defineProperty(obj, 'location', {get: () => location, set: v => navigateLocation(v)})
}
Object.defineProperties(document, {
  URL: {get: () => location.href},
  baseURI: {get: () => document.querySelector('base[href]')?.href || location.href}
})
