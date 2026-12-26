document.addEventListener('DOMContentLoaded', () => {
  document.getElementById('user').addEventListener('input', () => {
    document.querySelector('#status').textContent = 'Ready'
  })
})
