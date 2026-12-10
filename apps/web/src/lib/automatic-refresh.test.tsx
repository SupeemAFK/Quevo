import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { automaticRefreshOptions } from './automatic-refresh'

function createClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  })
}

function renderRefreshQuery(
  active: boolean,
  queryFn: () => Promise<string>,
  interval: number | false = 25,
) {
  const client = createClient()
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  const result = renderHook(
    ({ enabled }) =>
      useQuery({
        queryKey: ['automatic-refresh-test'],
        queryFn,
        ...automaticRefreshOptions(enabled, interval),
      }),
    { wrapper, initialProps: { enabled: active } },
  )
  return { ...result, client }
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('automatic queue refresh', () => {
  it('polls while active, pauses when inactive, and resumes when active again', async () => {
    const queryFn = vi
      .fn<() => Promise<string>>()
      .mockResolvedValueOnce('WAITING')
      .mockResolvedValue('CALLED')
    const { result, rerender, unmount, client } = renderRefreshQuery(true, queryFn)

    await waitFor(() => expect(queryFn).toHaveBeenCalledTimes(2), { timeout: 500 })
    expect(result.current.data).toBe('CALLED')
    rerender({ enabled: false })
    const callsWhenPaused = queryFn.mock.calls.length
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(queryFn).toHaveBeenCalledTimes(callsWhenPaused)
    rerender({ enabled: true })
    await waitFor(() => expect(queryFn.mock.calls.length).toBeGreaterThan(callsWhenPaused))
    unmount()
    client.clear()
  })

  it('retains the last successful state after a poll fails and supports manual retry', async () => {
    let calls = 0
    let failNext = false
    const queryFn = vi.fn(async () => {
      calls += 1
      if (failNext) {
        failNext = false
        throw new Error('temporary network failure')
      }
      return calls === 1 ? 'WAITING' : 'CALLED'
    })
    const { result, unmount, client } = renderRefreshQuery(true, queryFn, false)

    await waitFor(() => expect(result.current.data).toBe('WAITING'), { interval: 5 })
    failNext = true
    let failedFetch: Awaited<ReturnType<typeof result.current.refetch>> | undefined
    await act(async () => {
      failedFetch = await result.current.refetch()
    })
    expect(queryFn).toHaveBeenCalledTimes(2)
    expect(failedFetch?.isRefetchError).toBe(true)
    expect(failedFetch?.data).toBe('WAITING')

    let recoveredFetch: Awaited<ReturnType<typeof result.current.refetch>> | undefined
    await act(async () => {
      recoveredFetch = await result.current.refetch()
    })
    expect(recoveredFetch?.data).toBe('CALLED')
    expect(recoveredFetch?.isRefetchError).toBe(false)
    unmount()
    client.clear()
  })

  it('uses the ten-second interval and retries on focus or reconnect', () => {
    expect(automaticRefreshOptions(true)).toEqual({
      refetchInterval: 10_000,
      refetchIntervalInBackground: false,
      refetchOnWindowFocus: true,
      refetchOnReconnect: true,
    })
    expect(automaticRefreshOptions(false).refetchInterval).toBe(false)
  })
})
