const frameCallbacks = new Map()
let frameTimer = 0, frameID = 0

function requestAnimationFrame(callback) {
  if (typeof callback !== 'function') throw new TypeError('Expected callback')
  if (frameCallbacks.size >= 4096) throw new RangeError('Too many frame callbacks')
  if (!frameTimer) frameTimer = setTimeout(runFrame, 16 - Math.floor(host.now()) % 16)
  frameCallbacks.set(++frameID, callback)
  return frameID
}
function cancelAnimationFrame(id) {
  frameCallbacks.delete(Number(id))
  if (!frameCallbacks.size && frameTimer) {
    clearTimeout(frameTimer)
    frameTimer = 0
  }
}
function runFrame() {
  frameTimer = 0
  const time = host.now()
  for (const id of frameCallbacks.keys()) {
    tasks.push(() => {
      const fn = frameCallbacks.get(id)
      if (!fn) return
      frameCallbacks.delete(id)
      try { fn.call(globalThis, time) } catch (err) { reportError(err) }
    })
  }
}

const activeAnimations = new Set()
const timeline = {get currentTime() { return host.now() }}
document.timeline = timeline

class KeyframeEffect {
  constructor(target, frames, options = {}) {
    this.target = target
    this.setKeyframes(frames)
    this.timing = {delay: 0, endDelay: 0, duration: 0, iterations: 1, direction: 'normal', fill: 'auto', easing: 'linear'}
    this.updateTiming(typeof options === 'number' ? {duration: options} : options)
  }
  setKeyframes(frames) { this.frames = structuredClone(frames || []) }
  getKeyframes() {
    if (Array.isArray(this.frames)) return structuredClone(this.frames)
    const result = []
    for (const [name, value] of Object.entries(this.frames)) {
      const values = Array.isArray(value) ? value : [value]
      values.forEach((v, i) => { (result[i] ??= {})[name] = v })
    }
    return result
  }
  updateTiming(options = {}) {
    const t = {...this.timing, ...options}
    for (const key of ['duration', 'delay', 'endDelay', 'iterations']) {
      t[key] = key === 'duration' && t[key] === 'auto' ? 0 : Number(t[key])
      if (!Number.isFinite(t[key]) && !(key === 'iterations' && t[key] === Infinity)) throw new TypeError('Invalid timing')
    }
    if (t.duration < 0 || t.iterations < 0) throw new TypeError('Invalid timing')
    this.timing = t
    this.animation?.schedule()
  }
  getTiming() { return {...this.timing} }
  getComputedTiming() {
    const t = this.timing
    const activeDuration = t.duration ? t.duration * t.iterations : 0
    const endTime = Math.max(0, t.delay + activeDuration + t.endDelay)
    return {...t, activeDuration, endTime, localTime: this.animation?.currentTime ?? null}
  }
}

class Animation extends EventTarget {
  constructor(effect = null, clock = timeline) {
    super()
    this.id = ''
    this.timeline = clock
    this.effect = effect
    if (effect) effect.animation = this
    this.rate = 1
    this.playState = 'idle'
    this.pending = false
    this.startTime = this.hold = null
  }
  get ready() { return Promise.resolve(this) }
  get finished() {
    if (!this.completion) {
      this.completion = new Promise((resolve, reject) => {
        this.resolve = resolve
        this.reject = reject
      })
      if (this.playState === 'finished') this.resolve(this)
    }
    return this.completion
  }
  get currentTime() {
    return this.startTime === null ? this.hold : (host.now() - this.startTime) * this.rate
  }
  set currentTime(value) {
    this.hold = Number(value)
    this.startTime = this.playState === 'running' && this.rate ? host.now() - this.hold / this.rate : null
    this.schedule()
  }
  get playbackRate() { return this.rate }
  set playbackRate(value) {
    const time = this.currentTime
    this.rate = Number(value)
    if (time !== null) this.currentTime = time
  }
  updatePlaybackRate(rate) { this.playbackRate = rate }
  get endTime() { return this.effect?.getComputedTiming().endTime ?? 0 }
  schedule() {
    clearTimeout(this.timer)
    if (this.playState !== 'running' || !this.rate) return
    const remaining = ((this.rate < 0 ? 0 : this.endTime) - this.currentTime) / this.rate
    if (Number.isFinite(remaining)) this.timer = setTimeout(() => this.finish(), Math.max(0, Math.ceil(remaining)))
  }
  play() {
    let from = this.currentTime
    if (from === null || (this.rate > 0 ? from >= this.endTime : from <= 0)) from = this.rate < 0 ? this.endTime : 0
    if (this.playState === 'finished') this.completion = this.resolve = this.reject = null
    this.playState = 'running'
    activeAnimations.add(this)
    this.currentTime = from
  }
  pause() {
    this.hold = this.currentTime ?? 0
    this.startTime = null
    this.playState = 'paused'
    activeAnimations.add(this)
    clearTimeout(this.timer)
  }
  reverse() { this.playbackRate = -this.rate; this.play() }
  finish() {
    if (!this.rate || (this.rate > 0 && !Number.isFinite(this.endTime))) throw new DOMException('Cannot finish', 'InvalidStateError')
    if (this.playState === 'finished') return
    clearTimeout(this.timer)
    this.hold = this.rate < 0 ? 0 : this.endTime
    this.startTime = null
    this.playState = 'finished'
    activeAnimations.delete(this)
    this.resolve?.(this)
    tasks.push(() => this.dispatchEvent(new Event('finish')))
  }
  cancel() {
    if (this.playState === 'idle') return
    clearTimeout(this.timer)
    activeAnimations.delete(this)
    this.startTime = this.hold = null
    this.playState = 'idle'
    this.reject?.(new DOMException('Animation canceled', 'AbortError'))
    this.completion = this.resolve = this.reject = null
    tasks.push(() => this.dispatchEvent(new Event('cancel')))
  }
}
Element.prototype.animate = function(frames, options) {
  const animation = new Animation(new KeyframeEffect(this, frames, options))
  animation.id = options?.id || ''
  animation.play()
  return animation
}
Element.prototype.getAnimations = function(options = {}) {
  return [...activeAnimations].filter(a => a.effect?.target === this || (options.subtree && this.contains(a.effect?.target)))
}
Document.prototype.getAnimations = function() {
  return [...activeAnimations].filter(a => a.effect?.target?.getRootNode() === this)
}
