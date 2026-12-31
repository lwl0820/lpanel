import { afterEach, expect, test, vi } from 'vitest'
import { APIError, auth, canVisit, readOnly, request } from './api'
import { isRegisteredNode } from './nodes-api'
afterEach(() => vi.unstubAllGlobals())
test('只读账号可看汇总和管理自身安全，禁止进入运维、日志、文件和终端', () => {
  readOnly.value = true
  try {
    expect(['/', '/security', '/fleet', '/statistics', '/server/traffic'].every(canVisit)).toBe(true)
    expect(['/fleet/operations', '/logs', '/server/files', '/terminal', '/databases', '/tasks'].some(canVisit)).toBe(false)
  } finally {
    readOnly.value = false
  }
})
test('上传文件时由浏览器设置表单边界', async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({}))
  vi.stubGlobal('fetch', fetch)
  const body = new FormData()
  body.set('file', '测试')
  await request('/fleet/run', { method: 'POST', body })
  const options = fetch.mock.calls[0][1]
  expect(options.body).toBe(body)
  expect(new Headers(options.headers).has('content-type')).toBe(false)
})
test('登录通过同源会话发送账号密码', async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ username: '管理员' }), { status: 200 }))
  vi.stubGlobal('fetch', fetch)
  expect(await auth.login('管理员', 'password')).toEqual({ username: '管理员' })
  expect(fetch).toHaveBeenCalledWith('/api/v1/auth/login', expect.objectContaining({ credentials: 'same-origin', method: 'POST', body: JSON.stringify({ username: '管理员', password: 'password' }) }))
})
test('启用专用登录地址时通过该地址发送账号密码', async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ username: '管理员' }), { status: 200 }))
  vi.stubGlobal('fetch', fetch)
  await auth.login('管理员', 'password', '/private/login')
  expect(fetch).toHaveBeenCalledWith('/private/login', expect.objectContaining({ credentials: 'same-origin', method: 'POST', body: JSON.stringify({ username: '管理员', password: 'password' }) }))
})
test('验证码查询和换图使用对应的登录入口', async () => {
  const captcha = { required: true, image: 'data:image/png;base64,aW1hZ2U=' }
  const fetch = vi.fn().mockImplementation(() => Promise.resolve(Response.json(captcha)))
  vi.stubGlobal('fetch', fetch)
  expect(await auth.captcha('')).toEqual(captcha)
  expect(await auth.captcha('', true)).toEqual(captcha)
  expect(await auth.captcha('/private/login')).toEqual(captcha)
  expect(await auth.captcha('/private/login', true)).toEqual(captcha)
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    '/api/v1/auth/captcha',
    '/api/v1/auth/captcha?refresh=1',
    '/private/login?captcha=1',
    '/private/login?captcha=1&refresh=1',
  ])
  expect(fetch).toHaveBeenLastCalledWith('/private/login?captcha=1&refresh=1', expect.objectContaining({ cache: 'no-store', credentials: 'same-origin' }))
})
test('需要验证码时通过登录请求提交答案', async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({ username: '管理员' }))
  vi.stubGlobal('fetch', fetch)
  await auth.login('管理员', 'password', '/private/login', 'ABCD')
  expect(fetch).toHaveBeenCalledWith('/private/login', expect.objectContaining({ method: 'POST', body: JSON.stringify({ username: '管理员', password: 'password', captcha: 'ABCD' }) }))
})
test('错误响应保留状态、错误码和中文信息', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'unauthorized', message: '请先登录' } }), { status: 401 })))
  await expect(request('/auth/me')).rejects.toEqual(new APIError(401, 'unauthorized', '请先登录'))
})
test('Nginx HTML 错误页保留 HTTP 状态并显示中文', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('<html>502 Bad Gateway</html>', { status: 502 })))
  await expect(request('/auth/me')).rejects.toEqual(new APIError(502, 'invalid_response', '服务器返回异常（HTTP 502），请稍后重试'))
})
test('网络中断转换为中文错误', async () => {
  vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
  await expect(request('/auth/me')).rejects.toEqual(new APIError(0, 'network_error', '无法连接服务器，请检查网络后重试'))
})

test('服务器列表保留离线节点，待接入和过期命令不触发多节点导航', () => {
  const items = [{ state: 'pending' }, { state: 'expired' }, { state: 'offline' }, { state: 'online' }] as const
  expect(items.filter(isRegisteredNode).map(n => n.state)).toEqual(['offline', 'online'])
})

test('进入从节点后，业务请求、附件和日志都随节点切换，登录和节点列表仍由主面板处理', async () => {
  vi.resetModules()
  vi.stubGlobal('window', { location: { pathname: '/node/TEST234/server/files', hostname: 'hub.example' } })
  const fetch = vi.fn().mockImplementation(() => Promise.resolve(Response.json({})))
  vi.stubGlobal('fetch', fetch)
  const { auth, request } = await import('./api')
  const { nodes } = await import('./nodes-api')
  const { serverFiles } = await import('./server-files-api')
  const { projects } = await import('./projects-api')
  const { programs } = await import('./programs-api')
  const { dns } = await import('./dns-api')
  const { domains } = await import('./domain-api')
  await auth.me()
  await nodes.list(new AbortController().signal)
  await request('/server/monitor/summary')
  await projects.operation('op')
  await domains.detectPublicIP()
  await domains.setPublicIP('')
  await dns.list()
  await domains.resolve('site')
  await auth.logout()
  const base = '/api/v1/nodes/TEST234/proxy'
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    '/api/v1/auth/me', '/api/v1/nodes', base + '/server/monitor/summary', base + '/operations/op',
    base + '/system/access/public-ip/detect', base + '/system/access/public-ip',
    '/api/v1/dns/accounts', base + '/bindings/site/dns', '/api/v1/auth/logout',
  ])
  expect(serverFiles.downloadURL('/a&b')).toBe(base + '/server/files/download?path=%2Fa%26b')
  expect(projects.exportURL('a')).toBe(base + '/projects/a/export')
  expect(programs.logsURL('b')).toBe(base + '/programs/b/logs/stream')
})

test('从节点使用主面板 DNS 账户，解析地址单独取自当前节点', async () => {
  vi.resetModules()
  vi.stubGlobal('window', { location: { pathname: '/node/HK01/domains', hostname: 'hub.example' } })
  const fetch = vi.fn().mockImplementation((url: string) => Promise.resolve(Response.json(
    url === '/api/v1/dns/accounts' ? { accounts: [{ disabled: false }], public_ip: '1.1.1.1' } : { public_ip: '8.8.8.8' },
  )))
  vi.stubGlobal('fetch', fetch)
  const { dns } = await import('./dns-api')
  expect(await dns.bindingOptions()).toEqual({ enabled: true, address: '8.8.8.8' })
  const input = { name: '托管域名', provider: 'cloudflare' as const, secret: 'test-token', disabled: false }
  await dns.save('', input)
  await dns.save('cf', input)
  await dns.domains('cf')
  await dns.remove('cf')
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    '/api/v1/dns/accounts', '/api/v1/nodes/HK01/proxy/system/access',
    '/api/v1/dns/accounts', '/api/v1/dns/accounts/cf', '/api/v1/dns/accounts/cf/domains', '/api/v1/dns/accounts/cf',
  ])
  fetch.mockResolvedValueOnce(Response.json({ accounts: [{ disabled: false }], public_ip: '1.1.1.1' }))
    .mockResolvedValueOnce(Response.json({ public_ip: '' }))
  expect(await dns.bindingOptions()).toEqual({ enabled: true, address: '' })
})
