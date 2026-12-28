const crypto = {
  getRandomValues(view) {
    if (!ArrayBuffer.isView(view) || !/^(?:Ui|I|BigUi|BigI)nt(?:8|16|32|64)(?:Clamped)?Array$/.test(view.constructor.name)) {
      throw new DOMException('Expected an integer typed array', 'TypeMismatchError')
    }
    if (view.byteLength > 65536) throw new DOMException('Too many bytes', 'QuotaExceededError')
    new Uint8Array(view.buffer, view.byteOffset, view.byteLength).set(new Uint8Array(host.randomBytes(view.byteLength)))
    return view
  },
  randomUUID() {
    const b = new Uint8Array(host.randomBytes(16))
    b[6] = (b[6] & 15) | 64
    b[8] = (b[8] & 63) | 128
    return Array.from(b, (n, i) => ([4, 6, 8, 10].includes(i) ? '-' : '') + n.toString(16).padStart(2, '0')).join('')
  }
}
