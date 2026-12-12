async function request(path: string, method: string, body?: unknown) {
  const response = await fetch('/api/profiles' + path, {
    method,
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  })
  if (response.status === 401) {
    location.assign('/login')
    throw new Error('登录已过期')
  }
  const data = await response.json()
  if (!response.ok) throw new Error(data.error || '操作失败')
  return data
}

// A quick tab switch can remount the page while its previous read is still in flight.
let listing: ReturnType<typeof request> | undefined

export function profileAPI(path = '', method = 'GET', body?: unknown) {
  if (method !== 'GET') {
    return request(path, method, body).finally(() => {
      listing = undefined
    })
  }
  if (path) return request(path, method, body)
  if (listing) return listing
  const pending = request('', 'GET').finally(() => {
    if (listing === pending) listing = undefined
  })
  listing = pending
  return pending
}
