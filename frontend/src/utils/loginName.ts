import type { User } from '@/types'

// Matches NormalizeLoginName on the server. Nicknames are never credentials.
export function validLoginName(value: string): boolean {
  return /^[A-Za-z0-9一-鿿][A-Za-z0-9一-鿿_.-]{0,99}$/.test(value.trim())
}

export function accountLabel(user?: Pick<User, 'login_name' | 'username' | 'email'> | null): string {
  return user?.login_name || user?.username || user?.email || ''
}
