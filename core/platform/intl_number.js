// Round decimal digits before grouping. Multiplying by 100 in binary can move a tie below half.
function decimalDigits(text, options) {
  const [coefficient, exponent = 0] = text.split('e')
  const [integer, fraction = ''] = coefficient.split('.')
  let point = integer.length + Number(exponent) + (options.style === 'percent' ? 2 : 0)
  let digits = integer + fraction
  const start = digits.search(/[1-9]/)
  if (start < 0) {
    digits = '0'
    point = 1
  } else {
    digits = digits.slice(start)
    point -= start
  }
  const keep = options.maximumSignificantDigits ?? (point + options.maximumFractionDigits)
  if (keep < 0) {
    digits = '0'
    point = 1
  } else if (keep < digits.length) {
    const up = digits[keep] >= '5'
    digits = digits.slice(0, keep)
    if (up) {
      digits = String(BigInt(digits || '0') + 1n)
      if (digits.length > keep) point++
    }
  }
  const whole = point > 0 ? digits.slice(0, point).padEnd(point, '0') : '0'
  const partial = '0'.repeat(Math.max(0, -point)) + digits.slice(Math.max(point, 0))
  const min = options.minimumFractionDigits ?? Math.max(0, options.minimumSignificantDigits - point)
  return [whole.padStart(options.minimumIntegerDigits, '0'), partial.replace(/0+$/, '').padEnd(min, '0')]
}

intl.NumberFormat = intlConstructor('NumberFormat', (locale, o) => {
  const style = intlOption(o, 'style', ['decimal', 'currency', 'percent'], 'decimal')
  const options = {locale, numberingSystem: 'latn', style}
  if (o.currency !== undefined && !/^[a-zA-Z]{3}$/.test(o.currency)) throw new RangeError('invalid currency')
  if (style === 'currency') {
    if (o.currency === undefined) throw new TypeError('currency required')
    options.currency = String(o.currency).toUpperCase()
    options.currencyDisplay = intlOption(o, 'currencyDisplay', ['symbol', 'narrowSymbol', 'code', 'name'], 'symbol')
    options.currencySign = intlOption(o, 'currencySign', ['standard', 'accounting'], 'standard')
  }
  const symbols = host.numberSymbols(locale, options.currency || '', options.currencyDisplay || '')
  const scale = style === 'currency' ? symbols.scale : 0
  options.minimumIntegerDigits = intlInteger(o, 'minimumIntegerDigits', 1, 21, 1)
  if (o.minimumSignificantDigits !== undefined || o.maximumSignificantDigits !== undefined) {
    options.minimumSignificantDigits = intlInteger(o, 'minimumSignificantDigits', 1, 21, 1)
    options.maximumSignificantDigits = intlInteger(o, 'maximumSignificantDigits', options.minimumSignificantDigits, 21, 21)
  } else {
    const max = intlInteger(o, 'maximumFractionDigits', 0, 100)
    const min = intlInteger(o, 'minimumFractionDigits', 0, 100, Math.min(scale, max ?? scale))
    if (max < min) throw new RangeError('invalid fraction digits')
    options.minimumFractionDigits = min
    options.maximumFractionDigits = max ?? Math.max(min, style === 'decimal' ? 3 : scale)
  }
  options.useGrouping = o.useGrouping === false ? false : o.useGrouping === 'min2' ? 'min2' : o.useGrouping === true ? 'always' : 'auto'
  options.signDisplay = intlOption(o, 'signDisplay', ['auto', 'always', 'never', 'exceptZero', 'negative'], 'auto')
  options.notation = 'standard'

  const separators = symbols.decimal.match(/[^0-9]/g) || []
  const decimal = separators.pop() || '.'
  const group = /^fr(-|$)/.test(locale) && !locale.startsWith('fr-CA') ? '\u202f' : separators[0]
  const step = separators.length === 3 ? 2 : 3
  const min2 = options.useGrouping === 'min2' || options.useGrouping === 'auto' && /^(it|es(-ES)?)(-|$)/.test(locale) && !locale.startsWith('es-MX')
  const suffix = /^(fr|de|es|it|ru|pl|sv|da|fi|nb|cs|uk|hu|pt-PT)(-|$)/.test(locale) && !locale.startsWith('es-MX')
  function parts(value) {
    const n = typeof value === 'bigint' ? value : +value
    const negative = n < 0 || Object.is(n, -0)
    const body = []
    const add = (type, value) => body.push({type, value})
    let zero = false
    if (Number.isNaN(n)) add('nan', 'NaN')
    else if (n === Infinity || n === -Infinity) add('infinity', '∞')
    else {
      const [integer, fraction] = decimalDigits(String(negative ? -n : n), options)
      zero = !/[1-9]/.test(integer + fraction)
      const grouped = group && options.useGrouping && (!min2 || integer.length > 4)
      let end = grouped ? integer.length - 3 : 0
      for (let i = 0; i < end;) {
        const next = i + ((end - i) % step || step)
        add('integer', integer.slice(i, next))
        add('group', group)
        i = next
      }
      add('integer', integer.slice(Math.max(0, end)))
      if (fraction) {
        add('decimal', decimal)
        add('fraction', fraction)
      }
    }
    if (style === 'percent') {
      const before = symbols.percent.startsWith('%')
      const space = symbols.percent.includes('\u00a0')
      if (space) add('literal', '\u00a0')
      if (before) body.unshift({type: 'percentSign', value: '%'})
      else add('percentSign', '%')
    }
    if (style === 'currency') {
      const currency = {type: 'currency', value: symbols.symbol}
      const space = {type: 'literal', value: '\u00a0'}
      if (suffix) body.push(space, currency)
      else {
        if (/[A-Za-z]$/.test(symbols.symbol) || locale === 'pt-BR') body.unshift(space)
        body.unshift(currency)
      }
    }
    const sign = options.signDisplay
    if (negative && sign !== 'never' && (!zero || sign === 'always' || sign === 'auto')) {
      if (options.currencySign === 'accounting') {
        body.unshift({type: 'literal', value: '('})
        add('literal', ')')
      } else body.unshift({type: 'minusSign', value: '-'})
    } else if (sign === 'always' || (sign === 'exceptZero' && !zero && !Number.isNaN(n))) {
      body.unshift({type: 'plusSign', value: '+'})
    }
    return body
  }
  return {options, parts}
})

Number.prototype.toLocaleString = function toLocaleString(locales, options) {
  return new intl.NumberFormat(locales, options).format(Number.prototype.valueOf.call(this))
}
