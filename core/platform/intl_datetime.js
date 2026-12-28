const dateNames = {
  en: [
    'January February March April May June July August September October November December',
    'Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec',
    'Sunday Monday Tuesday Wednesday Thursday Friday Saturday',
    'Sun Mon Tue Wed Thu Fri Sat', ' at '
  ],
  fr: [
    'janvier février mars avril mai juin juillet août septembre octobre novembre décembre',
    'janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc.',
    'dimanche lundi mardi mercredi jeudi vendredi samedi',
    'dim. lun. mar. mer. jeu. ven. sam.', ' à '
  ],
  de: [
    'Januar Februar März April Mai Juni Juli August September Oktober November Dezember',
    'Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez.',
    'Sonntag Montag Dienstag Mittwoch Donnerstag Freitag Samstag',
    'So. Mo. Di. Mi. Do. Fr. Sa.', ' um '
  ],
  es: [
    'enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre',
    'ene feb mar abr may jun jul ago sept oct nov dic',
    'domingo lunes martes miércoles jueves viernes sábado',
    'dom lun mar mié jue vie sáb', ' a las '
  ],
  it: [
    'gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre',
    'gen feb mar apr mag giu lug ago set ott nov dic',
    'domenica lunedì martedì mercoledì giovedì venerdì sabato',
    'dom lun mar mer gio ven sab', ' alle ore '
  ],
  pt: [
    'janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro',
    'jan. fev. mar. abr. mai. jun. jul. ago. set. out. nov. dez.',
    'domingo segunda-feira terça-feira quarta-feira quinta-feira sexta-feira sábado',
    'dom. seg. ter. qua. qui. sex. sáb.', ' às '
  ],
  ja: ['', '', '日曜日 月曜日 火曜日 水曜日 木曜日 金曜日 土曜日', '日 月 火 水 木 金 土', ' '],
  zh: ['', '', '星期日 星期一 星期二 星期三 星期四 星期五 星期六', '周日 周一 周二 周三 周四 周五 周六', ' ']
}

function dateZone(value) {
  const name = value === undefined ? 'UTC' : String(value)
  if (/^(?:Etc\/)?(?:UTC|GMT)$/i.test(name)) return 'UTC'
  const offset = /^([+-])([01]\d|2[0-3])(?::?([0-5]\d))?$/.exec(name)
  if (offset) return offset[1] + offset[2] + ':' + (offset[3] || '00')
  if (/^[+-]/.test(name)) throw new RangeError('invalid time zone')
  return name
}

const dateStyles = ['short', 'medium', 'long', 'full']
const dateWidths = ['numeric', '2-digit']
const nameWidths = ['short', 'long', 'narrow']

function dateFields(o, dateStyle, timeStyle, lang, locale) {
  const fields = {}
  for (const name of ['weekday', 'era', 'year', 'month', 'day', 'hour', 'minute', 'second', 'timeZoneName']) {
    let widths = dateWidths
    if (name === 'month') widths = [...dateWidths, ...nameWidths]
    if (name === 'weekday' || name === 'era') widths = nameWidths
    if (name === 'timeZoneName') widths = ['short', 'long', 'shortOffset', 'longOffset', 'shortGeneric', 'longGeneric']
    const value = intlOption(o, name, widths)
    if (value) fields[name] = value
  }
  if (o.fractionalSecondDigits !== undefined) fields.fractionalSecondDigits = intlInteger(o, 'fractionalSecondDigits', 1, 3)
  if ((dateStyle || timeStyle) && Object.keys(fields).length) throw new TypeError('cannot mix styles and date parts')
  if (dateStyle) {
    fields.year = dateStyle === 'short' && /^(en(-US|-AU)?|de|es|it)$/.test(lang === 'en' ? locale : lang) ? '2-digit' : 'numeric'
    fields.day = 'numeric'
    fields.month = dateStyle === 'short' ? 'numeric' : dateStyle === 'medium' ? 'short' : 'long'
    if (dateStyle === 'full') fields.weekday = 'long'
    if ((lang === 'de' || lang === 'ja') && ['short', 'medium'].includes(dateStyle)) fields.day = fields.month = '2-digit'
  }
  if (timeStyle) {
    fields.hour = 'numeric'
    fields.minute = '2-digit'
    if (timeStyle !== 'short') fields.second = '2-digit'
    if (timeStyle === 'long' || timeStyle === 'full') fields.timeZoneName = timeStyle === 'long' ? 'short' : 'long'
  }
  if (!['weekday', 'year', 'month', 'day', 'hour', 'minute', 'second', 'fractionalSecondDigits'].some(k => fields[k])) {
    fields.year = fields.month = fields.day = 'numeric'
  }
  return fields
}

function zoneLabel(t, width) {
  if (width === 'short' || width === 'shortGeneric') return t.zone
  if (!t.offset) return width === 'long' ? 'Coordinated Universal Time' : 'GMT'
  const minutes = Math.abs(t.offset)
  const long = width.startsWith('long')
  const h = String(Math.floor(minutes / 60)).padStart(long ? 2 : 1, '0')
  const m = long || minutes % 60 ? ':' + String(minutes % 60).padStart(2, '0') : ''
  return 'GMT' + (t.offset < 0 ? '-' : '+') + h + m
}

function dateFormatter(locale, o) {
  const lang = locale.split('-')[0]
  const names = dateNames[lang]
  const timeZone = dateZone(o.timeZone)
  const at = host.timeZone(timeZone)
  if (!at) throw new RangeError('invalid time zone')
  const dateStyle = intlOption(o, 'dateStyle', dateStyles)
  const timeStyle = intlOption(o, 'timeStyle', dateStyles)
  const fields = dateFields(o, dateStyle, timeStyle, lang, locale)
  const options = {locale, calendar: 'gregory', numberingSystem: 'latn', timeZone}
  const eastAsian = lang === 'ja' || lang === 'zh'
  const frenchCanada = locale.startsWith('fr-CA')
  const monthFirst = /^en($|-US|-CA|-PH)/.test(locale)
  const numeric = dateWidths.includes(fields.month)
  const iso = numeric && /^(en|fr)-CA/.test(locale)
  if (fields.day && numeric && (iso || /^(en-GB|fr|pt|it)/.test(locale))) {
    fields.month = fields.day = '2-digit'
  }
  if (fields.hour) {
    const default12 = monthFirst || /^en-(AU|NZ|IN)/.test(locale)
    const cycle = intlOption(o, 'hourCycle', ['h11', 'h12', 'h23', 'h24'], default12 ? 'h12' : 'h23')
    options.hourCycle = o.hour12 === undefined ? cycle : o.hour12 ? 'h12' : 'h23'
    options.hour12 = options.hourCycle === 'h11' || options.hourCycle === 'h12'
    if (!options.hour12 && lang !== 'ja' && lang !== 'es' && (fields.minute || !['zh', 'it'].includes(lang))) fields.hour = '2-digit'
    if (fields.minute) fields.minute = '2-digit'
  }
  if (fields.minute && fields.second) fields.second = '2-digit'
  if (dateStyle) options.dateStyle = dateStyle
  if (timeStyle) options.timeStyle = timeStyle
  if (!dateStyle && !timeStyle) Object.assign(options, fields)

  function parts(value = Date.now()) {
    const stamp = Math.trunc(+value)
    if (!(Math.abs(stamp) <= 8640000000000000)) throw new RangeError('invalid time value')
    const t = at(stamp)
    const out = []
    const add = (type, value) => out.push({type, value})
    const literal = value => { if (value) add('literal', value) }
    const digits = (key, n) => fields[key] === '2-digit' ? String(n).padStart(2, '0').slice(-2) : String(n)
    function named(key, index) {
      const word = names[index + (fields[key] === 'short' ? 1 : 0)].split(' ')[t[key] - (key === 'month' ? 1 : 0)]
      return fields[key] === 'narrow' ? word[0] : word
    }

    const order = iso || eastAsian ? ['year', 'month', 'day'] :
      monthFirst ? ['month', 'day', 'year'] : ['day', 'month', 'year']
    const date = order.filter(key => fields[key])
    if (fields.weekday && !eastAsian) {
      add('weekday', named('weekday', 2))
      if (date.length) literal(lang === 'fr' || lang === 'it' ? ' ' : ', ')
    }
    for (const [i, key] of date.entries()) {
      if (i > 0) {
        if (iso) literal('-')
        else if (numeric || !fields.month) literal(lang === 'de' ? '.' : '/')
        else if (monthFirst && key === 'year' && fields.day) literal(', ')
        else if (lang === 'de' && date[i-1] === 'day') literal('. ')
        else if (lang === 'pt' || lang === 'es' && fields.month === 'long') literal(' de ')
        else if (!eastAsian) literal(' ')
      }
      const n = key === 'year' && t.year <= 0 ? 1 - t.year : t[key]
      add(key, key === 'month' && !numeric && !eastAsian ? named('month', 0) : digits(key, n))
      if (eastAsian && !numeric) literal({year: '年', month: '月', day: '日'}[key])
    }
    if (fields.weekday && eastAsian) {
      const parens = lang === 'ja' && fields.weekday === 'short' && date.length
      if (parens) literal('(')
      add('weekday', named('weekday', 2))
      if (parens) literal(')')
    }
    if (fields.era) {
      if (out.length) literal(' ')
      add('era', t.year <= 0 ? 'BC' : 'AD')
    }

    const clock = ['hour', 'minute', 'second'].filter(key => fields[key])
    if (out.length && clock.length) {
      literal(fields.month === 'long' ? names[4] : eastAsian || lang === 'fr' ? ' ' : ', ')
    }
    let hour = t.hour
    if (options.hour12) hour = hour % 12 || (options.hourCycle === 'h12' ? 12 : 0)
    else if (options.hourCycle === 'h24' && hour === 0) hour = 24
    if (options.hour12 && eastAsian) add('dayPeriod', (lang === 'ja' ? ['午前', '午後'] : ['上午', '下午'])[Number(t.hour >= 12)])
    for (const [i, key] of clock.entries()) {
      if (i > 0) literal(frenchCanada ? key === 'minute' ? ' h ' : ' min ' : ':')
      add(key, digits(key, key === 'hour' ? hour : t[key]))
    }
    if (fields.hour && !fields.minute) {
      if (frenchCanada) literal(' h')
      if (lang === 'de' && !options.hour12) literal(' Uhr')
      if (eastAsian) literal(lang === 'ja' ? '時' : '时')
    }
    if (fields.fractionalSecondDigits) {
      if (fields.second) literal(['fr', 'de', 'pt', 'es', 'it'].includes(lang) ? ',' : '.')
      add('fractionalSecond', String(t.ms).padStart(3, '0').slice(0, fields.fractionalSecondDigits))
    }
    if (frenchCanada && fields.second) literal(' s')
    if (options.hour12 && !eastAsian) {
      literal(' ')
      add('dayPeriod', t.hour >= 12 ? 'PM' : 'AM')
    }
    if (fields.timeZoneName) {
      if (out.length) literal(' ')
      add('timeZoneName', zoneLabel(t, fields.timeZoneName))
    }
    return out
  }
  return {options, parts}
}

intl.DateTimeFormat = intlConstructor('DateTimeFormat', dateFormatter,
  locale => Object.hasOwn(dateNames, locale.split('-')[0]))

for (const method of ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString']) {
  Date.prototype[method] = function(locales, options = {}) {
    const stamp = Date.prototype.getTime.call(this)
    if (Number.isNaN(stamp)) return 'Invalid Date'
    const date = method !== 'toLocaleTimeString'
    const time = method !== 'toLocaleDateString'
    if (!date && options.dateStyle || !time && options.timeStyle) throw new TypeError('incompatible date style')
    const keys = []
    if (date) keys.push('weekday', 'year', 'month', 'day')
    if (time) keys.push('hour', 'minute', 'second', 'fractionalSecondDigits')
    if (!options.dateStyle && !options.timeStyle && !keys.some(key => options[key] !== undefined)) {
      options = Object.create(Object(options))
      if (date) options.year = options.month = options.day = 'numeric'
      if (time) options.hour = options.minute = options.second = 'numeric'
    }
    return new intl.DateTimeFormat(locales, options).format(stamp)
  }
}
