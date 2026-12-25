const location = {
  get href() { return url },
  set href(v) { host.navigate(v) },
  assign(v) { host.navigate(v) },
  replace(v) { host.navigate(v, true) },
  toString() { return url }
}
for (const obj of [globalThis, document]) {
  Object.defineProperty(obj, 'location', {get: () => location, set: v => host.navigate(v)})
}
