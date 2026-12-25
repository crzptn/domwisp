function storage(tab) {
  const call = (op, key = '', value = '') => host.storage(tab, op, key, value)
  const keys = () => Array.from(call('keys') || [])
  const methods = {
    get length() { return call('length') },
    key(i) { return keys()[Number(i)] ?? null },
    getItem(k) { return call('get', String(k)) },
    setItem(k, v) {
      if (!call('set', String(k), String(v))) throw new Error('QuotaExceededError')
    },
    removeItem(k) { call('remove', String(k)) },
    clear() { call('clear') }
  }
  return new Proxy(Object.create(methods), {
    get(obj, k) { return k in obj ? obj[k] : methods.getItem(k) ?? undefined },
    set(obj, k, v) { methods.setItem(k, v); return true },
    deleteProperty(obj, k) { methods.removeItem(k); return true },
    has(obj, k) { return k in obj || methods.getItem(k) !== null },
    ownKeys: keys,
    getOwnPropertyDescriptor(obj, k) {
      const value = methods.getItem(k)
      if (value !== null) return {value, writable: true, configurable: true, enumerable: true}
    }
  })
}
