class TextEncoder {
  get encoding() { return 'utf-8' }
  get [Symbol.toStringTag]() { return 'TextEncoder' }
  encode(input = '') { return new Uint8Array(host.encodeText(String(input))) }
  encodeInto(input, dest) {
    if (!(dest instanceof Uint8Array)) throw new TypeError('expected Uint8Array')
    const bytes = this.encode(input)
    let written = Math.min(dest.length, bytes.length)
    while (written && (bytes[written] & 0xc0) === 0x80) written--
    const prefix = bytes.subarray(0, written)
    dest.set(prefix)
    return {read: host.decodeText(prefix).length, written}
  }
}

class TextDecoder {
  constructor(label = 'utf-8', options = {}) {
    if (!/^(utf-?8|unicode-1-1-utf-8|unicode11utf8|unicode20utf8|x-unicode20utf8)$/i.test(String(label).trim())) {
      throw new RangeError('unsupported encoding')
    }
    this.fatal = !!options?.fatal
    this.ignoreBOM = !!options?.ignoreBOM
    this.tail = null
    this.started = false
  }
  get encoding() { return 'utf-8' }
  get [Symbol.toStringTag]() { return 'TextDecoder' }
  decode(input = new Uint8Array(), options = {}) {
    if (!(input instanceof ArrayBuffer) && !ArrayBuffer.isView(input)) throw new TypeError('expected buffer')
    let bytes = asBytes(input)
    if (this.tail) {
      const joined = new Uint8Array(this.tail.length + bytes.length)
      joined.set(this.tail)
      joined.set(bytes, this.tail.length)
      bytes = joined
    }
    const stream = !!options?.stream
    const first = !this.started
    this.tail = null
    this.started = false
    const {text, read} = host.decodeUTF8(bytes, stream, this.fatal)
    if (read < bytes.length) this.tail = bytes.slice(read)
    this.started = stream && (!first || read > 0)
    return first && !this.ignoreBOM && text.charCodeAt(0) === 0xfeff ? text.slice(1) : text
  }
}

class TextDecoderStream {
  constructor(label, options) {
    const decoder = new TextDecoder(label, options)
    this.encoding = decoder.encoding
    this.fatal = decoder.fatal
    this.ignoreBOM = decoder.ignoreBOM
    const {readable, writable} = new TransformStream({
      transform(chunk, controller) {
        const text = decoder.decode(chunk, {stream: true})
        if (text) controller.enqueue(text)
      },
      flush(controller) {
        const text = decoder.decode()
        if (text) controller.enqueue(text)
      }
    })
    this.readable = readable
    this.writable = writable
  }
}

class TextEncoderStream {
  constructor() {
    const encoder = new TextEncoder()
    this.encoding = encoder.encoding
    let high = ''
    const {readable, writable} = new TransformStream({
      transform(chunk, controller) {
        let text = high + String(chunk)
        high = /[\ud800-\udbff]$/.test(text) ? text.slice(-1) : ''
        if (high) text = text.slice(0, -1)
        if (text) controller.enqueue(encoder.encode(text))
      },
      flush(controller) {
        if (high) controller.enqueue(encoder.encode(high))
      }
    })
    this.readable = readable
    this.writable = writable
  }
}

function btoa(input) {
  input = String(input)
  if (/[^\x00-\xff]/.test(input)) throw new DOMException('Expected a binary string', 'InvalidCharacterError')
  return host.packBytes(Uint8Array.from(input, c => c.charCodeAt(0)).buffer)
}

function atob(input) {
  let text = String(input).replace(/[\t\n\f\r ]/g, '')
  if (text.length % 4 === 0) text = text.replace(/={1,2}$/, '')
  if (text.length % 4 === 1 || /[^A-Za-z0-9+/]/.test(text)) throw new DOMException('Invalid base64', 'InvalidCharacterError')
  const bytes = new Uint8Array(host.unpackBytes(text.padEnd(Math.ceil(text.length / 4) * 4, '=')))
  let result = ''
  for (let i = 0; i < bytes.length; i += 4096) result += String.fromCharCode(...bytes.subarray(i, i + 4096))
  return result
}
