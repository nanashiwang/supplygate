import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export const ticketStates = ['pending', 'accepted', 'developing', 'scheduled', 'released', 'declined', 'duplicate'] as const
export type TicketStatus = typeof ticketStates[number]

export interface Ticket {
  id: number
  email?: string
  subject: string
  status: TicketStatus
  created_at: string
  updated_at: string
}
export interface TicketMessage {
  id: number
  from_admin: boolean
  body: string
  created_at: string
}

export function ticketAPI(admin: boolean) {
  const path = admin ? '/admin/tickets' : '/tickets'
  return {
    async list(page: number, status: TicketStatus | '', signal: AbortSignal) {
      return (await apiClient.get<PaginatedResponse<Ticket>>(path, { params: { page, status }, signal })).data
    },
    async create(subject: string, body: string) {
      return (await apiClient.post<{ id: number }>('/tickets', { subject, body })).data
    },
    async messages(id: number, before?: number) {
      return (await apiClient.get<TicketMessage[]>(`${path}/${id}/messages`, { params: { before } })).data
    },
    async reply(id: number, body: string) {
      await apiClient.post(`${path}/${id}/messages`, { body })
    },
    async setStatus(id: number, status: TicketStatus) {
      await apiClient.put(`/admin/tickets/${id}/status`, { status })
    }
  }
}
