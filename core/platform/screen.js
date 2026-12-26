const screen = Object.freeze({
  width: host.screenWidth, height: host.screenHeight,
  availWidth: host.screenWidth, availHeight: host.screenHeight,
  colorDepth: host.colorDepth, pixelDepth: host.colorDepth,
  orientation: Object.freeze({
    type: host.screenWidth > host.screenHeight ? 'landscape-primary' : 'portrait-primary',
    angle: 0
  })
})

function mediaFeature(term) {
  const pair = /^\(\s*([\w-]+)\s*:\s*([^\s)]+)\s*\)$/.exec(term)
  if (!pair) return false
  const [, name, value] = pair
  if (name === 'orientation') return value === (host.width > host.height ? 'landscape' : 'portrait')
  const feature = /^(?:(min|max)-)?(width|height|resolution)$/.exec(name)
  const size = /^(\d*\.?\d+)(px|em|rem|dpi|dppx|x)?$/.exec(value)
  if (!feature || !size) return false
  const [, bound, axis] = feature
  const unit = size[2]
  let target = Number(size[1])
  let actual
  if (axis === 'resolution') {
    if (!['dpi', 'dppx', 'x'].includes(unit)) return false
    actual = host.devicePixelRatio * (unit === 'dpi' ? 96 : 1)
  } else {
    if (unit === 'em' || unit === 'rem') target *= 16
    else if (unit !== 'px' && (target || unit)) return false
    actual = host[axis]
  }
  return bound === 'min' ? actual >= target : bound === 'max' ? actual <= target : actual === target
}

function mediaQuery(query) {
  const negated = /^not\s+/.test(query)
  const terms = query.replace(/^(not|only)\s+/, '').split(/\s+and\s+/)
  const type = terms[0].startsWith('(') ? 'all' : terms.shift()
  const matches = (type === 'screen' || type === 'all') && terms.every(mediaFeature)
  return negated ? !matches : matches
}

class MediaQueryList extends EventTarget {
  constructor(media) {
    super()
    this.media = String(media)
    this.matches = this.media.toLowerCase().split(',').some(q => mediaQuery(q.trim()))
    this.onchange = null
  }
  addListener(fn) { this.addEventListener('change', fn) }
  removeListener(fn) { this.removeEventListener('change', fn) }
}

function matchMedia(media) { return new MediaQueryList(media) }
