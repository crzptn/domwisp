const blobBytes = new WeakMap()
const formEntries = new WeakMap()
const selections = new WeakMap()

function asBytes(value) {
  if (value instanceof Blob) return blobBytes.get(value)
  if (value instanceof ArrayBuffer) return new Uint8Array(value)
  if (ArrayBuffer.isView(value)) return new Uint8Array(value.buffer, value.byteOffset, value.byteLength)
  return new Uint8Array(host.encodeText(String(value)))
}

class Blob {
  constructor(parts = [], options = {}) {
    const chunks = Array.from(parts, asBytes)
    const bytes = new Uint8Array(chunks.reduce((size, part) => size + part.length, 0))
    let offset = 0
    for (const chunk of chunks) {
      bytes.set(chunk, offset)
      offset += chunk.length
    }
    blobBytes.set(this, bytes)
    const type = String(options.type || '')
    this.type = /^[ -~]*$/.test(type) ? type.toLowerCase() : ''
  }
  get size() { return blobBytes.get(this).length }
  get [Symbol.toStringTag]() { return 'Blob' }
  async text() { return host.decodeText(blobBytes.get(this)) }
  async arrayBuffer() { return blobBytes.get(this).slice().buffer }
  slice(start, end, type) { return new Blob([blobBytes.get(this).slice(start, end)], {type}) }
}

class File extends Blob {
  constructor(parts, name, options = {}) {
    super(parts, options)
    this.name = String(name)
    this.lastModified = options.lastModified ?? Date.now()
  }
  get [Symbol.toStringTag]() { return 'File' }
}

class FileList {
  constructor(files = []) {
    this.length = files.length
    for (let i = 0; i < files.length; i++) this[i] = files[i]
    Object.freeze(this)
  }
  item(index) { return this[Number(index)] ?? null }
  *[Symbol.iterator]() {
    for (let i = 0; i < this.length; i++) yield this[i]
  }
  get [Symbol.toStringTag]() { return 'FileList' }
}

function selectedFiles(input) {
  if (input.tagName !== 'INPUT' || input.type !== 'file') return null
  if (!selections.has(input)) selections.set(input, new FileList())
  return selections.get(input)
}

function clearFiles(input) {
  selections.delete(input)
  host.clearFiles(ids.get(input))
}

function uploadFiles(input, files) {
  const list = Array.from(files, f => new File([f.data], f.name, {type: f.type}))
  selections.set(input, new FileList(list))
  changed(input)
}

function formValue(value, filename) {
  if (value instanceof File && filename === undefined) return value
  if (value instanceof Blob) return new File([value], filename === undefined ? 'blob' : filename, value)
  if (filename !== undefined) throw new TypeError('filename requires a Blob')
  return String(value)
}

class FormData {
  constructor(form, submitter) {
    formEntries.set(this, [])
    if (form === undefined) return
    if (form?.tagName !== 'FORM' || !ids.has(form)) throw new TypeError('expected form')
    if (submitter != null && (submitter.form !== form ||
        !(submitter.type === 'submit' || (submitter.tagName === 'BUTTON' && !submitter.type)))) {
      throw new TypeError('invalid submitter')
    }
    for (const field of host.formFields(ids.get(form), ids.get(submitter) || 0) || []) {
      if (!field.File) {
        this.append(field.Name, field.Value)
        continue
      }
      const files = selectedFiles(wrap(field.Input))
      if (!files.length) this.append(field.Name, new File([], '', {type: 'application/octet-stream'}))
      for (const file of files) this.append(field.Name, file)
    }
    const event = new Event('formdata', {bubbles: true})
    event.formData = this
    form.dispatchEvent(event)
  }
  get [Symbol.toStringTag]() { return 'FormData' }
  append(name, value, filename) {
    if (arguments.length < 2) throw new TypeError('expected name and value')
    formEntries.get(this).push([String(name), formValue(value, filename)])
  }
  set(name, value, filename) {
    if (arguments.length < 2) throw new TypeError('expected name and value')
    name = String(name)
    const list = formEntries.get(this)
    const first = list.findIndex(([key]) => key === name)
    const entry = [name, formValue(value, filename)]
    if (first < 0) list.push(entry)
    else {
      list[first] = entry
      formEntries.set(this, list.filter(([key], i) => i === first || key !== name))
    }
  }
  get(name) {
    name = String(name)
    return formEntries.get(this).find(([key]) => key === name)?.[1] ?? null
  }
  getAll(name) {
    name = String(name)
    return formEntries.get(this).filter(([key]) => key === name).map(pair => pair[1])
  }
  has(name) { return this.get(name) !== null }
  delete(name) {
    name = String(name)
    formEntries.set(this, formEntries.get(this).filter(([key]) => key !== name))
  }
  *entries() {
    for (let i = 0; i < formEntries.get(this).length; i++) yield formEntries.get(this)[i].slice()
  }
  *keys() { for (const [key] of this) yield key }
  *values() { for (const [, value] of this) yield value }
  [Symbol.iterator]() { return this.entries() }
  forEach(fn, receiver) {
    for (const [key, value] of this) fn.call(receiver, value, key, this)
  }
}

function multipartFields(data) {
  return formEntries.get(data).map(([Name, value]) => value instanceof File
    ? {Name, File: true, Filename: value.name, Type: value.type, Data: blobBytes.get(value)}
    : {Name, Value: value})
}
