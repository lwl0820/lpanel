import type { Binding } from './domain-api'
import type { UpgradeState } from './upgrade-api'
export type CertState = 'valid' | 'expiring' | 'expired' | 'requesting' | 'failed' | 'disabled'
interface Renewal { kind: 'cert-expiring'; binding: Binding; days: number }
export type Todo = { kind: 'cert-failed'; binding: Binding } | Renewal | { kind: 'upgrade' }
const DAY = 24 * 60 * 60 * 1000
export const EXPIRING_DAYS = 30
export function certificateActionLabel(binding: Binding): string {
  if (binding.certificate_status === 'enabled') return '续期证书'
  if (binding.certificate_status === 'failed') return '重新申请证书'
  return '申请证书'
}
export function daysLeft(expiresAt: string, now: Date): number | null {
  if (!expiresAt) return null
  const time = new Date(expiresAt).getTime()
  if (Number.isNaN(time)) return null
  return Math.floor((time - now.getTime()) / DAY)
}
export function certState(b: Binding, now: Date): CertState {
  if (b.certificate_status === 'requesting') return 'requesting'
  if (b.certificate_status === 'failed') return 'failed'
  if (b.certificate_status !== 'enabled') return 'disabled'
  const days = daysLeft(b.expires_at, now)
  if (days === null || days > EXPIRING_DAYS) return 'valid'
  return days < 0 ? 'expired' : 'expiring'
}
export function overviewTodos(bindings: Binding[], upgrade: UpgradeState, now: Date): Todo[] {
  const todos: Todo[] = []
  const renewals: Renewal[] = []
  for (const binding of bindings) {
    if (binding.certificate_status === 'failed') todos.push({ kind: 'cert-failed', binding })
    if (binding.certificate_status !== 'enabled') continue
    const days = daysLeft(binding.expires_at, now)
    if (days !== null && days <= EXPIRING_DAYS) renewals.push({ kind: 'cert-expiring', binding, days })
  }
  todos.push(...renewals.sort((a, b) => a.days - b.days))
  if (upgrade.available) todos.push({ kind: 'upgrade' })
  return todos
}
