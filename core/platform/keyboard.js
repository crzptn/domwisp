let active = null
let keyboardFocus = true
function matchesFocus(element, pseudo) {
  if (pseudo === ':focus-within') return !!active && element.contains(active)
  if (element !== active) return false
  return pseudo === ':focus' || keyboardFocus || element.isContentEditable ||
    element.tagName === 'TEXTAREA' || element.tagName === 'INPUT'
}
Object.defineProperty(document, 'activeElement', {
  get() {
    let node = active
    while (node && node !== document) node = node.parentNode
    return node ? active : document.body
  }
})

function focusElement(node) {
  if (active === node) return
  const previous = active
  active = null
  if (previous) {
    previous.dispatchEvent(new Event('blur'))
    previous.dispatchEvent(new Event('focusout', {bubbles: true}))
  }
  active = node
  if (node) {
    node.dispatchEvent(new Event('focus'))
    node.dispatchEvent(new Event('focusin', {bubbles: true}))
  }
}

class KeyboardEvent extends Event {
  constructor(type, options = {}) {
    super(type, options)
    this.key = options.key || ''
    this.code = options.code || ''
    this.shiftKey = !!options.shiftKey
    this.ctrlKey = !!options.ctrlKey
    this.altKey = !!options.altKey
    this.metaKey = !!options.metaKey
  }
}

function press(shortcut) {
  const parts = shortcut.split('+')
  const key = parts.pop() || '+'
  const code = /^[a-z]$/i.test(key) ? 'Key' + key.toUpperCase()
    : /^[0-9]$/.test(key) ? 'Digit' + key : key === ' ' ? 'Space' : key
  const options = {
    key, code, bubbles: true, cancelable: true,
    ctrlKey: parts.includes('Control') || parts.includes('Ctrl'),
    metaKey: parts.includes('Meta'), shiftKey: parts.includes('Shift'),
    altKey: parts.includes('Alt')
  }
  const target = document.activeElement || document
  const down = new KeyboardEvent('keydown', options)
  if (target.dispatchEvent(down) && !down.ctrlKey && !down.altKey && !down.metaKey) {
    if (key === 'Tab') {
      const order = Array.from(host.tabOrder() || [], wrap)
      if (order.length) {
        const i = order.indexOf(target)
        const next = down.shiftKey ? (i < 1 ? order.length - 1 : i - 1) : (i + 1) % order.length
        order[next].focus()
      }
    } else if (!host.disabled(ids.get(target))) {
      defaultKey(target, key)
    }
  }
  const releaseTarget = document.activeElement || document
  releaseTarget.dispatchEvent(new KeyboardEvent('keyup', options))
}

function defaultKey(target, key) {
  const tag = target.tagName
  const multiline = tag === 'TEXTAREA' || target.isContentEditable
  if (key === 'Enter' && !multiline) {
    if (tag === 'BUTTON' || tag === 'A' || ['submit', 'button'].includes(target.type)) {
      target.click()
    } else if (tag === 'INPUT' && target.form) {
      const button = target.form.querySelector('button:not([type]),button[type=submit],input[type=submit]')
      if (!button) target.form.requestSubmit()
      else if (!host.disabled(ids.get(button))) button.click()
    }
    return
  }
  if (key === ' ' && (tag === 'BUTTON' || ['checkbox', 'radio'].includes(target.type))) {
    target.click()
    return
  }
  if (!multiline && (tag !== 'INPUT' || !['', 'text', 'email', 'search', 'url', 'tel', 'password'].includes(target.type))) return
  if (target.hasAttribute('readonly') || target.getAttribute('aria-readonly') === 'true') return
  const property = target.isContentEditable ? 'textContent' : 'value'
  const text = target[property]
  if (key === 'Backspace') target[property] = Array.from(text).slice(0, -1).join('')
  else if (key === 'Enter') target[property] = text + '\n'
  else if (Array.from(key).length === 1) target[property] = text + key
  else return
  target.dispatchEvent(new Event('input', {bubbles: true}))
}
