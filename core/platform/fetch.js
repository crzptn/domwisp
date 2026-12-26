async function fetch(input, options = {}) {
  if (options.credentials && options.credentials !== 'same-origin' && options.credentials !== 'include') {
    throw new TypeError('unsupported credentials mode')
  }
  const headers = Object.create(null)
  for (const key of Object.keys(options.headers || {})) headers[key.toLowerCase()] = options.headers[key]
  const type = options.body instanceof URLSearchParams ? 'application/x-www-form-urlencoded;charset=UTF-8' : 'text/plain'
  const r = host.fetch(String(input), options.method || 'GET', String(options.body ?? ''),
    headers['content-type'] || type, headers.authorization || '', headers['x-csrf-token'] || '')
  if (!r) throw new TypeError('request failed')
  return {
    status: r.status, ok: r.status >= 200 && r.status < 300, url: r.url,
    text: async () => r.body, json: async () => JSON.parse(r.body)
  }
}
