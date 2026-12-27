import { expect, it } from 'vitest'
import type { Operation } from './api'
import { bindingMessages, panelLoginURL } from './domain-api'

it('复制带 IPv6 地址的面板登录入口', () => {
  const access = { panel_port: 8443, panel_domain: '2001:db8::1', https: true, login_path: '/my-entry' }
  expect(panelLoginURL(access)).toBe('https://[2001:db8::1]:8443/my-entry')
  expect(panelLoginURL(access, '[2001:db8::2]')).toBe('https://[2001:db8::2]:8443/my-entry')
})

it('仅添加解析时显示实际结果，未匹配的域名不会提示证书已启用', () => {
  const op: Operation = {
    id: 'op', kind: 'dns', status: 'success', error: '', created_at: '', updated_at: '',
    log: 'test.example.com：未匹配到 DNS 账户，请自行确认解析',
  }
  const [label, message] = bindingMessages(op, 'test.example.com')
  expect(label).toContain('DNS')
  expect(typeof message === 'function' ? message(op) : message).toBe(op.log)
})
