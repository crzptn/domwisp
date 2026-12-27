import increment, {count} from './state.js'
export const name = 'counter'
increment()
document.querySelector('p').textContent = [
  document.title, document.readyState, document.currentScript === null,
  new URL(import.meta.url).pathname, count
].join('|')
