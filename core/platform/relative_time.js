const relativeUnits = ['second', 'minute', 'hour', 'day', 'week', 'month', 'quarter', 'year']
const relativeNames = {
  en: ['second minute hour day week month quarter year', 'seconds minutes hours days weeks months quarters years', 'in #', '# ago', 'yesterday|today|tomorrow', 'now'],
  fr: ['seconde minute heure jour semaine mois trimestre an', 'secondes minutes heures jours semaines mois trimestres ans', 'dans #', 'il y a #', 'hier|aujourd’hui|demain', 'maintenant'],
  de: ['Sekunde Minute Stunde Tag Woche Monat Quartal Jahr', 'Sekunden Minuten Stunden Tagen Wochen Monaten Quartalen Jahren', 'in #', 'vor #', 'gestern|heute|morgen', 'jetzt'],
  es: ['segundo minuto hora día semana mes trimestre año', 'segundos minutos horas días semanas meses trimestres años', 'dentro de #', 'hace #', 'ayer|hoy|mañana', 'ahora'],
  pt: ['segundo minuto hora dia semana mês trimestre ano', 'segundos minutos horas dias semanas meses trimestres anos', 'em #', 'há #', 'ontem|hoje|amanhã', 'agora'],
  it: ['secondo minuto ora giorno settimana mese trimestre anno', 'secondi minuti ore giorni settimane mesi trimestri anni', 'tra #', '# fa', 'ieri|oggi|domani', 'ora'],
  ja: ['秒 分 時間 日 週間 か月 四半期 年', '', '#後', '#前', '昨日|今日|明日', '今'],
  zh: ['秒 分钟 小时 天 周 个月 季度 年', '', '#后', '#前', '昨天|今天|明天', '现在']
}

intl.RelativeTimeFormat = intlConstructor('RelativeTimeFormat', (locale, o) => {
  const numeric = intlOption(o, 'numeric', ['always', 'auto'], 'always')
  const style = intlOption(o, 'style', ['long', 'short', 'narrow'], 'long')
  const lang = locale.split('-')[0]
  const names = relativeNames[lang]
  const number = new intl.NumberFormat(locale)
  function parts(input, unit) {
    const n = +input
    unit = String(unit).replace(/s$/, '')
    const index = relativeUnits.indexOf(unit)
    if (!Number.isFinite(n) || index === -1) throw new RangeError('invalid relative time')
    const literal = value => ({type: 'literal', value})
    if (numeric === 'auto') {
      if (unit === 'second' && !n) return [literal(names[5])]
      if (unit === 'day' && [-1, 0, 1].includes(n)) return [literal(names[4].split('|')[n + 1])]
      if (lang === 'en' && index >= 4 && [-1, 0, 1].includes(n)) return [literal(['last ', 'this ', 'next '][n + 1] + unit)]
      if (lang === 'en' && !n) return [literal('this ' + unit)]
    }
    const plural = Math.abs(n) !== 1 && !(lang === 'fr' && Math.abs(n) < 2)
    const label = (plural && names[1] || names[0]).split(' ')[index]
    const [before, after] = names[n < 0 || Object.is(n, -0) ? 3 : 2].split('#')
    const result = number.formatToParts(Math.abs(n)).map(part => ({...part, unit}))
    if (before) result.unshift(literal(before))
    result.push(literal((lang === 'ja' || lang === 'zh' ? '' : ' ') + label + after))
    return result
  }
  return {options: {locale, style, numeric, numberingSystem: 'latn'}, parts}
}, locale => Object.hasOwn(relativeNames, locale.split('-')[0]))
