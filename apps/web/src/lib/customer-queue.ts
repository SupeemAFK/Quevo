import { queryOptions } from '@tanstack/react-query'
import { createServerFn } from '@tanstack/react-start'
import { getCookie, setResponseHeader } from '@tanstack/react-start/server'
import { createApiClient } from './api-client'
import { SESSION_COOKIE_NAME } from './session'

export type JoinQueueInput = {
  branchId: string
  serviceId: string
  queueId?: string
  requestAnswers?: Record<string, string>
}

export function joinCustomerQueue(selection: JoinQueueInput, files: File[] = []) {
  if (!files.length) return joinQueue({ data: selection })
  const { branchId, serviceId, ...request } = selection
  const form = new FormData()
  form.set('branchId', branchId)
  form.set('serviceId', serviceId)
  form.set('request', JSON.stringify(request))
  for (const file of files) form.append('documents', file)
  return joinQueueWithDocuments({ data: form })
}

function apiBaseUrl() {
  return (process.env.API_BASE_URL ?? 'http://localhost:8080').replace(/\/$/, '')
}

function sessionToken() {
  const token = getCookie(SESSION_COOKIE_NAME)
  if (!token) throw new Error('Please sign in to continue.')
  return token
}

export const getAvailableServices = createServerFn({ method: 'GET' }).handler(async () => {
  setResponseHeader('Cache-Control', 'private, no-store')
  const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET('/services', {
    headers: { Authorization: `Bearer ${sessionToken()}` },
  })

  if (!response.ok || !data) throw new Error('Could not load services. Please try again.')
  return data.items
})

export const getActiveCustomerTickets = createServerFn({ method: 'GET' }).handler(async () => {
  setResponseHeader('Cache-Control', 'private, no-store')
  const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
    '/tickets/active',
    {
      headers: { Authorization: `Bearer ${sessionToken()}` },
    },
  )

  if (!response.ok || !data)
    throw new Error('Could not load your active tickets. Please try again.')
  return data.items
})

export const joinQueue = createServerFn({ method: 'POST' })
  .validator((data: JoinQueueInput) => data)
  .handler(async ({ data }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const {
      data: ticket,
      error,
      response,
    } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/branches/{branchId}/services/{serviceId}/tickets',
      {
        params: {
          path: { branchId: data.branchId, serviceId: data.serviceId },
        },
        body:
          data.queueId || data.requestAnswers
            ? { queueId: data.queueId, requestAnswers: data.requestAnswers }
            : undefined,
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (error?.code === 'queue_paused') throw new Error(error.message)
    if (response.status === 409) {
      throw new Error(
        'You already have an active ticket. Wait until it is completed, skipped, cancelled, or marked as a no-show before joining another service.',
      )
    }
    if (error?.code === 'invalid_request_answers' || error?.code === 'invalid_ticket_documents')
      throw new Error(error.message)
    if (response.status === 404) throw new Error('This service is no longer available.')
    if (!response.ok || !ticket) throw new Error('Could not join the queue. Please try again.')
    return ticket
  })

const joinQueueWithDocuments = createServerFn({ method: 'POST' })
  .validator((data: FormData) => data)
  .handler(async ({ data }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const branchId = encodeURIComponent(String(data.get('branchId') ?? ''))
    const serviceId = encodeURIComponent(String(data.get('serviceId') ?? ''))
    data.delete('branchId')
    data.delete('serviceId')
    const {
      data: ticket,
      error,
      response,
    } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/branches/{branchId}/services/{serviceId}/tickets/with-documents',
      {
        params: { path: { branchId, serviceId } },
        body: { documents: [] },
        bodySerializer: () => data,
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !ticket) {
      throw new Error(error?.message ?? 'Could not join the queue. Please try again.')
    }
    return ticket
  })

export const cancelCustomerTicket = createServerFn({ method: 'POST' })
  .validator((ticketId: string) => ticketId)
  .handler(async ({ data: ticketId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data: ticket, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/tickets/{ticketId}/cancel',
      {
        params: { path: { ticketId } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (response.status === 404) throw new Error('The ticket could not be found.')
    if (response.status === 409) throw new Error('This ticket can no longer be cancelled.')
    if (!response.ok || !ticket) throw new Error('Could not cancel your ticket. Please try again.')
    return ticket
  })

export const getCustomerTicket = createServerFn({ method: 'GET' })
  .validator((ticketId: string) => ticketId)
  .handler(async ({ data: ticketId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/tickets/{ticketId}',
      {
        params: { path: { ticketId } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (response.status === 404) throw new Error('The ticket could not be found.')
    if (!response.ok || !data) throw new Error('Could not load your ticket. Please try again.')
    return data
  })

export const customerQueueOptions = (customerID: string) =>
  queryOptions({
    queryKey: ['customer', customerID, 'queue'],
    queryFn: async () => {
      const [services, activeTickets] = await Promise.all([
        getAvailableServices(),
        getActiveCustomerTickets(),
      ])
      return { services, activeTickets }
    },
  })

export const customerTicketOptions = (customerID: string, ticketId: string) =>
  queryOptions({
    queryKey: ['customer', customerID, 'tickets', ticketId],
    queryFn: () => getCustomerTicket({ data: ticketId }),
  })

export const submitTicketFeedback = createServerFn({ method: 'POST' })
  .validator((data: { ticketId: string; rating: number; comment?: string }) => data)
  .handler(async ({ data: { ticketId, ...body } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/tickets/{ticketId}/feedback',
      {
        params: { path: { ticketId } },
        body,
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok && error?.code !== 'feedback_already_submitted') {
      throw new Error(error?.message ?? 'Could not submit your feedback. Please try again.')
    }
  })
