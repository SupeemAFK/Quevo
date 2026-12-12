import { queryOptions } from '@tanstack/react-query'
import { createServerFn } from '@tanstack/react-start'
import { getCookie, setResponseHeader } from '@tanstack/react-start/server'
import type { components } from '@/client/api/schema'
import { createApiClient } from './api-client'
import { SESSION_COOKIE_NAME } from './session'

export type ManagedBranch = components['schemas']['queue.ManagedBranch']
export type ManagedService = components['schemas']['queue.ManagedService']

type CreateServiceInput = {
  branchId: string
  name: string
}

type UpdateServiceInput = {
  branchId: string
  serviceId: string
  name: string
  active: boolean
}

function apiBaseUrl() {
  return (process.env.API_BASE_URL ?? 'http://localhost:8080').replace(/\/$/, '')
}

function sessionToken() {
  const token = getCookie(SESSION_COOKIE_NAME)
  if (!token) throw new Error('Please sign in to continue.')
  return token
}

function catalogError(status: number) {
  if (status === 403) return new Error('You are not assigned to this branch.')
  if (status === 404) return new Error('This service is no longer available.')
  if (status === 409) return new Error('A service with that name already exists in this branch.')
  if (status === 400) return new Error('Enter a service name between 1 and 80 characters.')
  return new Error('Could not save the service catalog. Please try again.')
}

export const getManagedBranches = createServerFn({ method: 'GET' }).handler(async () => {
  setResponseHeader('Cache-Control', 'private, no-store')
  const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
    '/manager/branches',
    { headers: { Authorization: `Bearer ${sessionToken()}` } },
  )

  if (response.status === 403) throw catalogError(403)
  if (!response.ok || !data) throw new Error('Could not load your assigned branches.')
  return data.items
})

export const getManagedServices = createServerFn({ method: 'GET' })
  .validator((branchId: string) => branchId)
  .handler(async ({ data: branchId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/services',
      {
        params: { path: { branchId } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (!response.ok || !data) throw catalogError(response.status)
    return data.items
  })

export const createManagedService = createServerFn({ method: 'POST' })
  .validator((data: CreateServiceInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/manager/branches/{branchId}/services',
      {
        params: { path: { branchId: input.branchId } },
        body: { name: input.name },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (response.status !== 201 || !data) throw catalogError(response.status)
    return data
  })

export const updateManagedService = createServerFn({ method: 'POST' })
  .validator((data: UpdateServiceInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PATCH(
      '/manager/branches/{branchId}/services/{serviceId}',
      {
        params: { path: { branchId: input.branchId, serviceId: input.serviceId } },
        body: { name: input.name, active: input.active },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )

    if (response.status !== 204) throw catalogError(response.status)
  })

export const managedBranchesOptions = queryOptions({
  queryKey: ['manager', 'branches'],
  queryFn: getManagedBranches,
})

export const managedServicesOptions = (branchId: string) =>
  queryOptions({
    queryKey: ['manager', branchId, 'services'],
    queryFn: () => getManagedServices({ data: branchId }),
    enabled: Boolean(branchId),
  })

export type ManagerQueue = components['schemas']['queue.ManagerQueue']
export type ManagerCounter = components['schemas']['queue.ManagerCounter']
export type ManagerOperator = components['schemas']['queue.ManagerOperator']

type CreateQueueInput = { branchId: string; serviceId: string; name: string }
type UpdateQueueInput = {
  branchId: string
  queueId: string
  name: string
  active: boolean
}
type CreateCounterInput = { branchId: string; name: string }
type UpdateCounterInput = {
  branchId: string
  counterId: string
  name: string
  active: boolean
}
type SetCounterAssignmentsInput = {
  branchId: string
  counterId: string
  queueIds: string[]
  operatorIds: string[]
}
type SetQueueAssignmentsInput = {
  branchId: string
  queueId: string
  operatorIds: string[]
}

function queueCatalogError(status: number, kind: string) {
  if (status === 403) return new Error('You are not assigned to this branch.')
  if (status === 404) return new Error(`This ${kind} is no longer available.`)
  if (status === 400)
    return new Error(`Review the ${kind} name, membership, and branch-scoped assignments.`)
  return new Error(`Could not save the ${kind}. Please try again.`)
}

export const getManagedQueues = createServerFn({ method: 'GET' })
  .validator((data: { branchId: string; serviceId?: string }) => data)
  .handler(async ({ data }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data: body, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/queues',
      {
        params: {
          path: { branchId: data.branchId },
          query: data.serviceId ? { serviceId: data.serviceId } : undefined,
        },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !body) throw queueCatalogError(response.status, 'queue')
    return body.items
  })

export const createManagedQueue = createServerFn({ method: 'POST' })
  .validator((data: CreateQueueInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/manager/branches/{branchId}/services/{serviceId}/queues',
      {
        params: { path: { branchId: input.branchId, serviceId: input.serviceId } },
        body: { name: input.name },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 201) throw queueCatalogError(response.status, 'queue')
  })

export const updateManagedQueue = createServerFn({ method: 'POST' })
  .validator((data: UpdateQueueInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PATCH(
      '/manager/branches/{branchId}/queues/{queueId}',
      {
        params: { path: { branchId: input.branchId, queueId: input.queueId } },
        body: { name: input.name, active: input.active },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 204) throw queueCatalogError(response.status, 'queue')
  })

export const getManagedCounters = createServerFn({ method: 'GET' })
  .validator((branchId: string) => branchId)
  .handler(async ({ data: branchId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/counters',
      { params: { path: { branchId } }, headers: { Authorization: `Bearer ${sessionToken()}` } },
    )
    if (!response.ok || !data) throw queueCatalogError(response.status, 'counter')
    return data.items
  })

export const createManagedCounter = createServerFn({ method: 'POST' })
  .validator((data: CreateCounterInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).POST(
      '/manager/branches/{branchId}/counters',
      {
        params: { path: { branchId: input.branchId } },
        body: { name: input.name },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 201) throw queueCatalogError(response.status, 'counter')
  })

export const updateManagedCounter = createServerFn({ method: 'POST' })
  .validator((data: UpdateCounterInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PATCH(
      '/manager/branches/{branchId}/counters/{counterId}',
      {
        params: { path: { branchId: input.branchId, counterId: input.counterId } },
        body: { name: input.name, active: input.active },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 204) throw queueCatalogError(response.status, 'counter')
  })

export const setCounterAssignments = createServerFn({ method: 'POST' })
  .validator((data: SetCounterAssignmentsInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PUT(
      '/manager/branches/{branchId}/counters/{counterId}/assignments',
      {
        params: { path: { branchId: input.branchId, counterId: input.counterId } },
        body: { queueIds: input.queueIds, operatorIds: input.operatorIds },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 204) throw queueCatalogError(response.status, 'counter')
  })

export const setQueueAssignments = createServerFn({ method: 'POST' })
  .validator((data: SetQueueAssignmentsInput) => data)
  .handler(async ({ data: input }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PUT(
      '/manager/branches/{branchId}/queues/{queueId}/assignments',
      {
        params: { path: { branchId: input.branchId, queueId: input.queueId } },
        body: { operatorIds: input.operatorIds },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (response.status !== 204) throw queueCatalogError(response.status, 'queue')
  })

export const getAssignableOperators = createServerFn({ method: 'GET' })
  .validator((branchId: string) => branchId)
  .handler(async ({ data: branchId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/operators',
      { params: { path: { branchId } }, headers: { Authorization: `Bearer ${sessionToken()}` } },
    )
    if (!response.ok || !data) throw new Error('Could not load operators. Please try again.')
    return data.items
  })

export const managedQueuesOptions = (branchId: string, serviceId: string) =>
  queryOptions({
    queryKey: ['manager', branchId, 'queues', serviceId],
    queryFn: () => getManagedQueues({ data: { branchId, serviceId } }),
    enabled: Boolean(branchId && serviceId),
  })

export const managedCountersOptions = (branchId: string) =>
  queryOptions({
    queryKey: ['manager', branchId, 'counters'],
    queryFn: () => getManagedCounters({ data: branchId }),
    enabled: Boolean(branchId),
  })

export const assignableOperatorsOptions = (branchId: string) =>
  queryOptions({
    queryKey: ['manager', branchId, 'operators'],
    queryFn: () => getAssignableOperators({ data: branchId }),
    enabled: Boolean(branchId),
  })

export const managedBranchQueuesOptions = (branchId: string) =>
  queryOptions({
    queryKey: ['manager', branchId, 'queues'],
    queryFn: () => getManagedQueues({ data: { branchId } }),
    enabled: Boolean(branchId),
  })

export const getServiceSummary = createServerFn({ method: 'GET' })
  .validator((data: { branchId: string; serviceId: string; from: string; to: string }) => data)
  .handler(async ({ data: { branchId, serviceId, from, to } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/services/{serviceId}/summary',
      {
        params: { path: { branchId, serviceId }, query: { from, to } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data)
      throw new Error(error?.message ?? 'Could not load this service summary. Please try again.')
    return data
  })

export const getTicketHistory = createServerFn({ method: 'GET' })
  .validator(
    (data: { scope: 'manager' | 'operator'; ticketId: string; limit: number; offset: number }) =>
      data,
  )
  .handler(async ({ data: { scope, ticketId, limit, offset } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      scope === 'manager'
        ? '/manager/tickets/{ticketId}/history'
        : '/operator/tickets/{ticketId}/history',
      {
        params: { path: { ticketId }, query: { limit, offset } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data) throw new Error(error?.message ?? 'Could not load ticket history.')
    return data
  })

export const getHistoryTickets = createServerFn({ method: 'GET' })
  .validator((data: { branchId: string; limit: number; offset: number }) => data)
  .handler(async ({ data: { branchId, limit, offset } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/history-tickets',
      {
        params: { path: { branchId }, query: { limit, offset } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data) throw new Error(error?.message ?? 'Could not load branch tickets.')
    return data
  })

type ServiceFormPath = { branchId: string; serviceId: string }
export type ServiceRequestFieldInput = components['schemas']['queue.ServiceRequestFieldInput']

export const getServiceRequestForm = createServerFn({ method: 'GET' })
  .validator((path: ServiceFormPath) => path)
  .handler(async ({ data: path }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/services/{serviceId}/request-form',
      { params: { path }, headers: { Authorization: `Bearer ${sessionToken()}` } },
    )
    if (!response.ok || !data) throw new Error(error?.message ?? 'Could not load the request form.')
    return data
  })

export const saveServiceRequestForm = createServerFn({ method: 'POST' })
  .validator((data: ServiceFormPath & { fields: ServiceRequestFieldInput[] }) => data)
  .handler(async ({ data: { branchId, serviceId, fields } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PUT(
      '/manager/branches/{branchId}/services/{serviceId}/request-form',
      {
        params: { path: { branchId, serviceId } },
        body: { fields },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data) throw new Error(error?.message ?? 'Could not save the request form.')
    return data
  })

export const setQueueJoinControl = createServerFn({ method: 'POST' })
  .validator(
    (data: {
      branchId: string
      queueId: string
      paused: boolean
      reason?: string
      resumeLocalAt?: string
    }) => data,
  )
  .handler(async ({ data: { branchId, queueId, ...body } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PUT(
      '/manager/branches/{branchId}/queues/{queueId}/join-control',
      {
        params: { path: { branchId, queueId } },
        body,
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok)
      throw new Error(error?.message ?? 'Could not change whether the queue accepts new tickets.')
  })

export const getBranchOperations = createServerFn({ method: 'GET' })
  .validator((branchId: string) => branchId)
  .handler(async ({ data: branchId }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/operations',
      {
        params: { path: { branchId } },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data) {
      throw new Error(error?.message ?? 'Could not refresh branch operations.')
    }
    return data
  })

export const setQueueWaitThreshold = createServerFn({ method: 'POST' })
  .validator((data: { branchId: string; queueId: string; minutes: number }) => data)
  .handler(async ({ data: { branchId, queueId, minutes } }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).PUT(
      '/manager/branches/{branchId}/queues/{queueId}/wait-threshold',
      {
        params: { path: { branchId, queueId } },
        body: { minutes },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok) throw new Error(error?.message ?? 'Could not save the wait threshold.')
  })

export const getServiceFeedback = createServerFn({ method: 'GET' })
  .validator((data: { branchId: string; serviceId: string }) => data)
  .handler(async ({ data: path }) => {
    setResponseHeader('Cache-Control', 'private, no-store')
    const { data, error, response } = await createApiClient(`${apiBaseUrl()}/api/v1`).GET(
      '/manager/branches/{branchId}/services/{serviceId}/feedback',
      {
        params: { path },
        headers: { Authorization: `Bearer ${sessionToken()}` },
      },
    )
    if (!response.ok || !data) {
      throw new Error(error?.message ?? 'Could not load service feedback.')
    }
    return data
  })
