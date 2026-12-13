import { queryOptions } from '@tanstack/react-query'
import { createServerFn } from '@tanstack/react-start'
import { getCookie, setResponseHeader } from '@tanstack/react-start/server'
import { createApiClient } from './api-client'
import { SESSION_COOKIE_NAME } from './session'

const listTicketDocuments = createServerFn({ method: 'GET' })
  .validator((ticketId: string) => ticketId)
  .handler(async ({ data: ticketId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const token = getCookie(SESSION_COOKIE_NAME)
    if (!token) throw new Error('Please sign in to continue.')
    const baseUrl = (process.env.API_BASE_URL ?? 'http://localhost:8080').replace(/\/$/, '')
    const { response, data } = await createApiClient(`${baseUrl}/api/v1`).GET(
      '/tickets/{ticketId}/documents',
      {
        params: { path: { ticketId } },
        headers: { Authorization: `Bearer ${token}` },
      },
    )
    if (!response.ok || !data) throw new Error('Could not load supporting documents.')
    return data.items
  })

export const ticketDocumentsOptions = (userId: string, ticketId: string) =>
  queryOptions({
    queryKey: ['ticket-documents', userId, ticketId],
    queryFn: () => listTicketDocuments({ data: ticketId }),
    gcTime: 0,
  })
