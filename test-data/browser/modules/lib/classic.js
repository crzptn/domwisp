document.title += 'classic'
const firstImport = import('./state.js')
document.querySelector('button').onclick = async () => {
  const state = await import('pkg/lib/state.js')
  if (state !== await firstImport) throw new Error('Duplicate module instance')
  state.default()
  document.title = state.label()
}
