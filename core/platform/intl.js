function intlLocales(input) {
  if (input === null) throw new TypeError('invalid locales')
  const list = typeof input === 'string' ? [input] : Array.from(input ?? [])
  const unique = new Set()
  for (const item of list) {
    if (typeof item !== 'string' && (!item || typeof item !== 'object')) throw new TypeError('invalid locale')
    const locale = host.locale(String(item))
    if (locale == null) throw new RangeError('invalid language tag')
    if (locale && locale !== 'und') unique.add(locale)
  }
  return [...unique]
}

function intlOption(options, key, choices, fallback) {
  const raw = options[key]
  if (raw === undefined) return fallback
  const value = String(raw)
  if (!choices.includes(value)) throw new RangeError('invalid ' + key)
  return value
}

function intlInteger(options, key, min, max, fallback) {
  const raw = options[key]
  if (raw === undefined) return fallback
  const value = Number(raw)
  if (!(value >= min && value <= max)) throw new RangeError('invalid ' + key)
  return Math.floor(value)
}

function intlConstructor(name, create, supported = () => true) {
  const instances = new WeakMap()
  const method = name === 'Collator' ? 'compare' : 'format'
  function state(receiver) {
    const value = instances.get(receiver)
    if (!value) throw new TypeError('invalid Intl.' + name + ' receiver')
    return value
  }
  function supportedLocalesOf(locales, options = {}) {
    intlOption(options, 'localeMatcher', ['lookup', 'best fit'])
    return intlLocales(locales).filter(supported)
  }
  function Constructor(locales, options = {}) {
    if (!(this instanceof Constructor)) return new Constructor(locales, options)
    const locale = supportedLocalesOf(locales, options)[0] || (supported(host.language) ? host.language : 'en-US')
    const instance = create(locale, options)
    if (instance.parts) instance.format = (...args) => instance.parts(...args).map(part => part.value).join('')
    instances.set(this, instance)
  }
  Object.defineProperties(Constructor, {
    name: {value: name}, supportedLocalesOf: {value: supportedLocalesOf, configurable: true, writable: true}
  })
  Object.defineProperties(Constructor.prototype, {
    [Symbol.toStringTag]: {value: 'Intl.' + name, configurable: true},
    [method]: {get() { return state(this)[method] }, configurable: true},
    resolvedOptions: {value() { return {...state(this).options} }, configurable: true, writable: true}
  })
  if (method === 'format') {
    Object.defineProperty(Constructor.prototype, 'formatToParts', {
      value(...args) { return state(this).parts(...args) }, configurable: true, writable: true
    })
  }
  return Constructor
}

const intl = {[Symbol.toStringTag]: 'Intl'}
Object.defineProperty(globalThis, 'Intl', {value: intl, writable: true, configurable: true})
intl.getCanonicalLocales = intlLocales
intl.Collator = intlConstructor('Collator', (locale, o) => {
  const usage = intlOption(o, 'usage', ['sort', 'search'], 'sort')
  const sensitivity = intlOption(o, 'sensitivity', ['base', 'accent', 'case', 'variant'], 'variant')
  const caseFirst = intlOption(o, 'caseFirst', ['upper', 'lower', 'false'], 'false')
  const numeric = o.numeric === undefined ? /-kn(?!-false)(-|$)/.test(locale) : !!o.numeric
  const ignorePunctuation = !!o.ignorePunctuation
  const compare = host.collator(locale, sensitivity, caseFirst, numeric, ignorePunctuation)
  return {
    options: {locale, usage, sensitivity, ignorePunctuation, collation: 'default', numeric, caseFirst},
    compare: (a, b) => compare(String(a), String(b))
  }
})

String.prototype.localeCompare = function localeCompare(other, locales, options) {
  return new intl.Collator(locales, options).compare(this, other)
}

intl.Locale = class Locale {
  constructor(tag, options = {}) {
    const parsed = host.locale(String(tag))
    if (!parsed) throw new RangeError('invalid language tag')
    const [language, ...rest] = parsed.split('-')
    const script = rest.find(x => /^[A-Z][a-z]{3}$/.test(x))
    const region = rest.find(x => /^[A-Z]{2}$|^\d{3}$/.test(x))
    this.language = options.language || language
    this.script = options.script || script
    this.region = options.region || region
    this.baseName = [this.language, this.script, this.region].filter(Boolean).join('-')
    this.tag = this.baseName + (parsed.match(/-u-.+/)?.[0] || '')
  }
  getTextInfo() {
    const rtl = this.script ? /^(Arab|Hebr|Syrc|Thaa)$/.test(this.script) : /^(ar|he|fa|ur|yi|ps|dv|ku)$/.test(this.language)
    return {direction: rtl ? 'rtl' : 'ltr'}
  }
  get textInfo() { return this.getTextInfo() }
  toString() { return this.tag }
}

const listWords = {
  en: [' and ', ' or '], de: [' und ', ' oder '], fr: [' et ', ' ou '],
  es: [' y ', ' o '], it: [' e ', ' o '], pt: [' e ', ' ou '],
  ja: ['、', 'または'], zh: ['和', '或']
}
intl.ListFormat = intlConstructor('ListFormat', (locale, o) => {
  const type = intlOption(o, 'type', ['conjunction', 'disjunction', 'unit'], 'conjunction')
  const style = intlOption(o, 'style', ['long', 'short', 'narrow'], 'long')
  const lang = locale.split('-')[0]
  const british = /^en-(GB|AU|NZ)\b/.test(locale)
  let separator = lang === 'zh' || lang === 'ja' ? '、' : ', '
  let last = listWords[lang][type === 'disjunction' ? 1 : 0]
  if (type === 'unit') {
    if (lang === 'zh' || lang === 'ja') last = separator = lang === 'zh' || style === 'narrow' ? '' : ' '
    else if (style === 'narrow' && lang !== 'de') last = separator = ' '
    else if (lang === 'en' || (lang === 'es' && style === 'short')) last = separator
  } else if (type === 'conjunction') {
    if (style === 'short' && lang === 'en' && !british) last = ' & '
    if (style === 'narrow' && ['en', 'fr', 'pt', 'zh'].includes(lang)) last = separator
  }
  function parts(input = []) {
    const items = [...input]
    const parts = []
    let end = last
    if (items.length > 2 && end !== separator) {
      if (lang === 'en' && !british) end = ',' + end
      if (lang === 'ja') end = '、' + end
    }
    for (const [i, value] of items.entries()) {
      if (typeof value !== 'string') throw new TypeError('expected a list of strings')
      const sep = i === items.length - 1 ? end : separator
      if (i && sep) parts.push({type: 'literal', value: sep})
      parts.push({type: 'element', value})
    }
    return parts
  }
  return {options: {locale, type, style}, parts}
}, locale => Object.hasOwn(listWords, locale.split('-')[0]))
