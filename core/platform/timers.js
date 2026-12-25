const timers = new Map()
let now = 0, timerID = 0

function setTimeout(fn, ms, ...args) {
  const id = ++timerID
  timers.set(id, {at: now + Math.max(0, Number(ms) || 0), run: () => fn(...args)})
  return id
}

function clearTimeout(id) { timers.delete(id) }

function advanceTimer(ms) {
  const end = now + ms
  let next
  for (const entry of timers) {
    if (entry[1].at <= end && (!next || entry[1].at < next[1].at)) next = entry
  }
  if (!next) { now = end; return -1 }
  timers.delete(next[0])
  now = next[1].at
  next[1].run()
  return end - now
}
