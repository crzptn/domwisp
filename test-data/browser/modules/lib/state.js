import {name} from '../assets/entry.js'
export let count = 0
export default function increment() { count++ }
export function label() { return name + ' ' + count }
