const currentURL = new URL(url)
const location = {
  get href() { return currentURL.href },
  set href(v) { host.navigate(String(v)) },
  get origin() { return currentURL.origin },
  assign(v) { host.navigate(String(v)) },
  replace(v) { host.navigate(String(v), true) },
  toString() { return currentURL.href }
}
for (const key of ['protocol', 'host', 'hostname', 'port', 'pathname', 'search', 'hash']) {
  Object.defineProperty(location, key, {
    get() { return currentURL[key] },
    set(value) {
      const target = new URL(url)
      target[key] = value
      host.navigate(target.href)
    }
  })
}
for (const obj of [globalThis, document]) {
  Object.defineProperty(obj, 'location', {get: () => location, set: v => host.navigate(String(v))})
}
Object.defineProperties(document, {
  URL: {get: () => location.href},
  baseURI: {get: () => document.querySelector('base[href]')?.href || location.href}
})
