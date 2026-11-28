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
