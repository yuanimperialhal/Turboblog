const tokenKey = 'turbo-blog-admin-token'

export function setToken(value: string) {
  if (value) localStorage.setItem(tokenKey, value)
  else localStorage.removeItem(tokenKey)
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
    this.name = 'ApiError'
  }
}

export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  if (!path.startsWith('/api/')) throw new Error('必须使用站内 API 路径')
  const headers = new Headers(init.headers)
  const token = localStorage.getItem(tokenKey)
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const response = await fetch(path, { ...init, headers, mode: 'same-origin' })
  const text = await response.text()
  let result
  try {
    result = text ? JSON.parse(text) : null
  } catch {
    throw new ApiError('博客服务暂时不可用，请稍后重试。', response.status)
  }
  if (!response.ok) throw new ApiError(result?.error || '请求失败，请稍后重试。', response.status)
  return result as T
}
