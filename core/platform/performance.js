const timings = []
class PerformanceEntry {
  constructor(name, entryType, startTime, duration, detail) {
    this.name = String(name)
    this.entryType = entryType
    this.startTime = startTime
    this.duration = duration
    this.detail = detail === undefined ? null : structuredClone(detail)
  }
  toJSON() { return {...this} }
}
function timingPoint(value, fallback) {
  if (value === undefined) return fallback
  if (typeof value === 'string') {
    for (let i = timings.length - 1; i >= 0; i--) {
      const entry = timings[i]
      if (entry.entryType === 'mark' && entry.name === value) return entry.startTime
    }
    throw new SyntaxError('unknown performance mark')
  }
  const n = Number(value)
  if (!(n >= 0 && Number.isFinite(n))) throw new TypeError('invalid time')
  return n
}
class PerformanceMark extends PerformanceEntry {
  constructor(name, options = {}) {
    super(name, 'mark', timingPoint(options.startTime, host.now()), 0, options.detail)
  }
}
class PerformanceMeasure extends PerformanceEntry {
  constructor(name, start, end, detail) {
    super(name, 'measure', start, end - start, detail)
  }
}
function recordTiming(entry) {
  if (timings.length === 4096) timings.shift()
  timings.push(entry)
  for (const observer of observers) observer.enqueue(entry)
  return entry
}
function clearTimings(type, name) {
  for (let i = timings.length - 1; i >= 0; i--) {
    if (timings[i].entryType === type && (name === undefined || timings[i].name === String(name))) timings.splice(i, 1)
  }
}
const performance = Object.assign(new EventTarget(), {
  timeOrigin: host.timeOrigin,
  now: () => host.now(),
  mark(name, options) { return recordTiming(new PerformanceMark(name, options)) },
  measure(name, start, end) {
    const o = start && typeof start === 'object' ? start : {start, end}
    let from = timingPoint(o.start, 0)
    let to = timingPoint(o.end, host.now())
    if (o.duration !== undefined) {
      if ((o.start === undefined) === (o.end === undefined)) throw new TypeError('duration needs one endpoint')
      const duration = timingPoint(o.duration)
      if (o.start === undefined) from = to - duration
      else to = from + duration
    }
    return recordTiming(new PerformanceMeasure(name, from, to, o.detail))
  },
  getEntries() { return timings.slice().sort((a, b) => a.startTime - b.startTime) },
  getEntriesByType(type) { return this.getEntries().filter(entry => entry.entryType === type) },
  getEntriesByName(name, type) {
    return this.getEntries().filter(entry => entry.name === name && (type === undefined || entry.entryType === type))
  },
  clearMarks(name) { clearTimings('mark', name) },
  clearMeasures(name) { clearTimings('measure', name) }
})

const observers = new Set()
class PerformanceObserver {
  static get supportedEntryTypes() { return ['mark', 'measure'] }
  constructor(callback) {
    if (typeof callback !== 'function') throw new TypeError('expected callback')
    this.callback = callback
    this.records = []
  }
  observe(options) {
    this.types = options.entryTypes || [options.type]
    observers.add(this)
    if (options.buffered) performance.getEntries().forEach(entry => this.enqueue(entry))
  }
  disconnect() {
    observers.delete(this)
    this.records.length = 0
  }
  takeRecords() { return this.records.splice(0) }
  enqueue(entry) {
    if (!this.types.includes(entry.entryType)) return
    if (this.records.push(entry) === 1) tasks.push(() => {
      const entries = this.takeRecords()
      if (entries.length) this.callback({
        getEntries: () => entries.slice(),
        getEntriesByType: type => entries.filter(e => e.entryType === type),
        getEntriesByName: (name, type) => entries.filter(e => e.name === name && (!type || type === e.entryType))
      }, this)
    })
  }
}
