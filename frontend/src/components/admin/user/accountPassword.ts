const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%&*'

export function generateAccountPassword(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), n => alphabet[n % alphabet.length]).join('')
}
