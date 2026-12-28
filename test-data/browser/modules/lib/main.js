import increment, {count} from 'counter'
import './first.js'
import './second.js'
export const name = 'counter'
increment()
document.querySelector('p').textContent = [
  document.title, document.readyState, document.currentScript === null,
  new URL(import.meta.url).pathname, count
].join('|')
