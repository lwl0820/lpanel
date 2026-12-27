import { hubRequest, nodeID } from './api'
import { domains } from './domain-api'

export const dnsProviders = {
  aliyun: { name: '阿里云', key: 'AccessKey ID', secret: 'AccessKey Secret', hint: '需要查询域名、查询解析记录和添加解析记录的权限。' },
  tencent: { name: '腾讯云', key: 'SecretId', secret: 'SecretKey', hint: '使用腾讯云 API 密钥，需有读取 DNSPod 域名、查询和添加记录的权限。' },
  dnspod: { name: 'DNSPod', key: '令牌 ID', secret: 'Token', hint: '使用 DNSPod 主账号的传统 API 令牌。使用 SecretId 和 SecretKey 时请选择腾讯云。' },
  cloudflare: { name: 'Cloudflare', key: '', secret: 'API Token', hint: '令牌需要区域读取和 DNS 编辑权限。新记录仅做 DNS 解析，不开启代理。' },
}

export interface DNSAccount {
  id: string
  name: string
  provider: keyof typeof dnsProviders
  email?: string
  disabled: boolean
}

export type DNSAccountInput = Omit<DNSAccount, 'id'> & { key_id?: string; secret?: string }

export const dns = {
  list: () => hubRequest<{ accounts: DNSAccount[]; public_ip: string }>('/dns/accounts'),
  save: (id: string, data: DNSAccountInput) => hubRequest<DNSAccount>(id ? `/dns/accounts/${id}` : '/dns/accounts', {
    method: id ? 'PUT' : 'POST', body: JSON.stringify(data),
  }),
  remove: (id: string) => hubRequest<{ ok: boolean }>(`/dns/accounts/${id}`, { method: 'DELETE' }),
  domains: (id: string) => hubRequest<string[]>(`/dns/accounts/${id}/domains`),
  async bindingOptions() {
    const { accounts, public_ip } = await dns.list()
    if (!accounts.some(account => !account.disabled)) return { enabled: false, address: '' }
    // 从节点的解析目标取自该节点的访问设置，账户列表里的 IP 属于主面板。
    const address = nodeID ? (await domains.access()).public_ip : public_ip
    return { enabled: true, address: address || '' }
  },
}
