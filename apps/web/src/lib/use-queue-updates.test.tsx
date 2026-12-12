import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useQueueUpdates } from './use-queue-updates'

class MockEventSource extends EventTarget {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  static instances: MockEventSource[] = []

  readyState = MockEventSource.CONNECTING
  close = vi.fn(() => {
    this.readyState = MockEventSource.CLOSED
  })
  onopen: ((event: Event) => void) | null = null
  onerror: ((event: Event) => void) | null = null

  constructor(readonly url: string) {
    super()
    MockEventSource.instances.push(this)
  }

  failClosed() {
    this.readyState = MockEventSource.CLOSED
    this.onerror?.(new Event('error'))
  }

  open() {
    this.readyState = MockEventSource.OPEN
    this.onopen?.(new Event('open'))
  }
}

afterEach(() => {
  MockEventSource.instances = []
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('useQueueUpdates', () => {
  it('retries closed streams with backoff and cancels pending retries on unmount', () => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', MockEventSource)
    const { unmount } = renderHook(() => useQueueUpdates(true, vi.fn()))

    expect(MockEventSource.instances).toHaveLength(1)
    const first = MockEventSource.instances[0]
    act(() => first.onerror?.(new Event('error')))
    act(() => vi.advanceTimersByTime(30_000))
    expect(MockEventSource.instances).toHaveLength(1)

    act(() => first.failClosed())
    act(() => vi.advanceTimersByTime(999))
    expect(MockEventSource.instances).toHaveLength(1)
    act(() => vi.advanceTimersByTime(1))
    expect(MockEventSource.instances).toHaveLength(2)

    const second = MockEventSource.instances[1]
    act(() => second.failClosed())
    act(() => vi.advanceTimersByTime(1_999))
    expect(MockEventSource.instances).toHaveLength(2)
    act(() => vi.advanceTimersByTime(1))
    expect(MockEventSource.instances).toHaveLength(3)

    const third = MockEventSource.instances[2]
    act(() => third.open())
    act(() => third.failClosed())
    act(() => vi.advanceTimersByTime(1_000))
    expect(MockEventSource.instances).toHaveLength(4)

    const fourth = MockEventSource.instances[3]
    act(() => fourth.failClosed())
    unmount()
    act(() => vi.advanceTimersByTime(30_000))
    expect(MockEventSource.instances).toHaveLength(4)
    expect(fourth.close).toHaveBeenCalledOnce()
  })
})
