function requestBody(body, headers) {
  if (body instanceof FormData) return {Fields: multipartFields(body)}
  if (body instanceof Blob || body instanceof ArrayBuffer || ArrayBuffer.isView(body)) {
    if (body.type && !headers['content-type']) headers['content-type'] = body.type
    return {Data: asBytes(body).slice()}
  }
  if (!headers['content-type']) {
    headers['content-type'] = body instanceof URLSearchParams
      ? 'application/x-www-form-urlencoded;charset=UTF-8' : 'text/plain'
  }
  return {Text: String(body ?? '')}
}

async function fetch(input, options = {}) {
  if (options.credentials && options.credentials !== 'same-origin' && options.credentials !== 'include') {
    throw new TypeError('unsupported credentials mode')
  }
  const headers = Object.create(null)
  for (const key of Object.keys(options.headers || {})) headers[key.toLowerCase()] = String(options.headers[key])
  const payload = requestBody(options.body, headers)
  const url = String(input), method = String(options.method || 'GET')
  const signal = options.signal
  const state = signalStates.get(signal)
  if (signal != null && !state) throw new TypeError('expected an AbortSignal')
  if (state?.aborted) throw state.reason
  const r = await new Promise((resolve, reject) => {
    const cancel = reason => {
      host.cancelRequest(id)
      reject(reason)
    }
    const id = host.fetchAsync(url, method, headers, payload, 0, false, result => {
      state?.cancel.delete(cancel)
      resolve(result)
    })
    if (!id) resolve(null)
    else state?.cancel.add(cancel)
  })
  if (!r || r.timeout) throw new TypeError('request failed')
  return {
    status: r.status, statusText: r.statusText, ok: r.status >= 200 && r.status < 300, url: r.url,
    text: async () => r.body, json: async () => JSON.parse(r.body)
  }
}
