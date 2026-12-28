export async function* parts(body) {
  const decoder = new TextDecoder('utf-8', {fatal: true})
  for await (const bytes of body) {
    yield decoder.decode(bytes, {stream: true})
  }
  yield decoder.decode()
}
