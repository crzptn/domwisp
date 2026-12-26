const viewTypes = new Map()
for (const name of [
  'DataView', 'Int8Array', 'Int16Array', 'Int32Array', 'Uint8Array', 'Uint8ClampedArray',
  'Uint16Array', 'Uint32Array', 'Float32Array', 'Float64Array', 'BigInt64Array', 'BigUint64Array'
]) {
  if (globalThis[name]) viewTypes.set(name, globalThis[name])
}

function dataCloneError() {
  const error = new Error('Value cannot be cloned')
  error.name = 'DataCloneError'
  return error
}

// A reference points into the node table, so cycles and shared map keys
// survive even when history is restored in a new JavaScript runtime.
function encodeGraph(value, persist = false) {
  const seen = new Map(), nodes = []
  function encode(v) {
    if (v === undefined) return ['undefined']
    if (typeof v === 'bigint') return ['bigint', String(v)]
    if (typeof v === 'number') {
      if (Object.is(v, -0)) return ['number', '-0']
      if (!Number.isFinite(v)) return ['number', String(v)]
    }
    if (typeof v === 'function' || typeof v === 'symbol') throw dataCloneError()
    if (v === null || typeof v !== 'object') return v
    if (!seen.has(v)) {
      const id = nodes.length
      seen.set(v, id)
      nodes.push(null)
      nodes[id] = node(v)
    }
    return ['ref', seen.get(v)]
  }
  function bytes(buffer) {
    return persist ? host.packBytes(buffer) : buffer.slice(0)
  }
  function node(v) {
    if (v instanceof EventTarget || v instanceof FormData || v === globalThis) throw dataCloneError()
    if (v instanceof Date) return ['date', encode(v.getTime())]
    if (v instanceof RegExp) return ['regexp', v.source, v.flags]
    if (v instanceof Map) return ['map', Array.from(v, ([k, x]) => [encode(k), encode(x)])]
    if (v instanceof Set) return ['set', Array.from(v, encode)]
    if (v instanceof ArrayBuffer) return ['buffer', bytes(v)]
    if (ArrayBuffer.isView(v)) {
      const name = Object.prototype.toString.call(v).slice(8, -1)
      if (!viewTypes.has(name)) throw dataCloneError()
      return ['view', name, encode(v.buffer), v.byteOffset, v instanceof DataView ? v.byteLength : v.length]
    }
    if (v instanceof File) return ['file', bytes(blobBytes.get(v).buffer), v.type, v.name, v.lastModified]
    if (v instanceof Blob) return ['blob', bytes(blobBytes.get(v).buffer), v.type]
    if (v instanceof Error) return ['error', v.name, v.message]
    const array = Array.isArray(v)
    if (!array && Object.prototype.toString.call(v) !== '[object Object]') throw dataCloneError()
    return [array ? 'array' : 'object', Object.keys(v).map(k => [k, encode(v[k])]), array ? v.length : 0]
  }
  return [encode(value), nodes]
}

function decodeGraph([rootValue, nodes]) {
  const copies = new Map()
  function decode(v) {
    if (!Array.isArray(v)) return v
    const [kind, id] = v
    if (kind === 'undefined') return undefined
    if (kind === 'bigint') return BigInt(id)
    if (kind === 'number') return Number(id)
    if (!copies.has(id)) copies.set(id, restore(id))
    return copies.get(id)
  }
  function bytes(v) { return typeof v === 'string' ? host.unpackBytes(v) : v }
  function restore(id) {
    const [type, a, b, c, d] = nodes[id]
    switch (type) {
      case 'date': return new Date(decode(a))
      case 'regexp': return new RegExp(a, b)
      case 'buffer': return bytes(a)
      case 'view': return new (viewTypes.get(a))(decode(b), c, d)
      case 'blob': return new Blob([bytes(a)], {type: b})
      case 'file': return new File([bytes(a)], c, {type: b, lastModified: d})
      case 'error': return Object.assign(new Error(b), {name: a})
    }
    const copy = type === 'map' ? new Map() : type === 'set' ? new Set() :
      type === 'array' ? new Array(b) : {}
    copies.set(id, copy)
    if (type === 'map') {
      for (const [key, value] of a) copy.set(decode(key), decode(value))
    } else if (type === 'set') {
      for (const value of a) copy.add(decode(value))
    } else {
      for (const [key, value] of a) {
        Object.defineProperty(copy, key, {value: decode(value), enumerable: true, writable: true, configurable: true})
      }
    }
    return copy
  }
  return decode(rootValue)
}

function structuredClone(value, options) {
  if (options?.transfer?.length) throw dataCloneError()
  return decodeGraph(encodeGraph(value))
}
