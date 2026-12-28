const styles = new WeakMap()
const styleOwners = new WeakMap()
function declarations(style) {
  const source = styleOwners.get(style).getAttribute('style') || ''
  const map = new Map()
  for (const rule of source.split(';')) {
    const i = rule.indexOf(':')
    if (i > 0) map.set(rule.slice(0, i).trim(), rule.slice(i + 1).trim())
  }
  return map
}
class CSSStyleDeclaration {
  get cssText() { return styleOwners.get(this).getAttribute('style') || '' }
  set cssText(text) { styleOwners.get(this).setAttribute('style', String(text)) }
  get length() { return declarations(this).size }
  item(index) { return [...declarations(this).keys()][index] || '' }
  getPropertyValue(key) { return (declarations(this).get(key) || '').replace(/\s*!important$/i, '') }
  getPropertyPriority(key) { return /!important$/i.test(declarations(this).get(key)) ? 'important' : '' }
  setProperty(key, value, priority = '') {
    if (priority && String(priority).toLowerCase() !== 'important') return
    const map = declarations(this)
    if (value == null || value === '') map.delete(key)
    else map.set(key, String(value) + (priority ? ' !important' : ''))
    this.cssText = [...map].map(([name, val]) => name + ': ' + val + ';').join(' ')
  }
  removeProperty(key) {
    const previous = this.getPropertyValue(key)
    this.setProperty(key, '')
    return previous
  }
}
function inlineStyle(el) {
  if (styles.has(el)) return styles.get(el)
  const cssName = key => key.replace(/[A-Z]/g, c => '-' + c.toLowerCase())
  const style = new Proxy(new CSSStyleDeclaration(), {
    get(target, key, receiver) {
      if (typeof key !== 'string' || key in target) return Reflect.get(target, key, receiver)
      if (/^\d+$/.test(key)) return receiver.item(key)
      return receiver.getPropertyValue(cssName(key))
    },
    set(target, key, value, receiver) {
      if (typeof key !== 'string' || key in target) return Reflect.set(target, key, value, receiver)
      receiver.setProperty(cssName(key), value)
      return true
    }
  })
  styleOwners.set(style, el)
  styles.set(el, style)
  return style
}

class DOMRect {
  constructor(x = 0, y = 0, width = 0, height = 0) {
    Object.assign(this, {x, y, width, height})
  }
  get top() { return Math.min(this.y, this.y + this.height) }
  get bottom() { return Math.max(this.y, this.y + this.height) }
  get left() { return Math.min(this.x, this.x + this.width) }
  get right() { return Math.max(this.x, this.x + this.width) }
  toJSON() { return {...this, top: this.top, bottom: this.bottom, left: this.left, right: this.right} }
}

function pixelSize(el, key) {
  if (!el.isConnected || el.hidden || el.style.display === 'none') return 0
  if (el === document.documentElement) return key === 'height' ? host.height : host.width
  const raw = el.style[key] || el.getAttribute(key) || ''
  return /^\d+(\.\d+)?(px)?$/.test(raw) ? parseFloat(raw) : 0
}

function getComputedStyle(el) {
  const css = el.style
  return new Proxy(css, {
    get(target, key) {
      const value = target[key]
      if (typeof value === 'function') return value.bind(target)
      if (value !== '') return value
      switch (key) {
        case 'display': return el.hidden ? 'none' : 'block'
        case 'visibility': return 'visible'
        case 'position': return 'static'
        case 'direction': return el.getAttribute('dir') || 'ltr'
        case 'width': case 'height': return pixelSize(el, key) + 'px'
        case 'opacity': return '1'
        default: return value
      }
    }
  })
}

const CSS = {
  escape(value) {
    const text = String(value)
    let result = ''
    for (let i = 0; i < text.length; i++) {
      const c = text[i], code = text.charCodeAt(i)
      if (!code) result += '\ufffd'
      else if (code < 32 || code === 127 || (i === 0 || i === 1 && text[0] === '-') && /[0-9]/.test(c)) {
        result += '\\' + code.toString(16) + ' '
      } else if (code >= 128 || /[a-zA-Z0-9_]/.test(c) || c === '-' && text.length > 1) result += c
      else result += '\\' + c
    }
    return result
  },
  supports(condition) {
    const match = /^selector\((.+)\)$/.exec(condition)
    if (match) {
      try { document.documentElement.matches(match[1]); return true } catch {}
    }
    return false
  }
}

class CSSStyleSheet {
  constructor() {
    this.cssRules = []
    this.disabled = false
    this.ownerNode = null
    this.href = null
    this.type = 'text/css'
  }
  replaceSync(text) {
    this.cssRules = String(text).split('}').filter(s => s.trim()).map(s => ({cssText: s.trim() + '}'}))
  }
  async replace(text) { this.replaceSync(text); return this }
  insertRule(text, index = 0) {
    if (index < 0 || index > this.cssRules.length) throw new DOMException('invalid rule index', 'IndexSizeError')
    this.cssRules.splice(index, 0, {cssText: String(text)})
    return index
  }
  deleteRule(index) {
    if (index < 0 || index >= this.cssRules.length) throw new DOMException('invalid rule index', 'IndexSizeError')
    this.cssRules.splice(index, 1)
  }
}
