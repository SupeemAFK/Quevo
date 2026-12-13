import { useEffect, useRef } from 'react'

const INITIAL_RETRY_DELAY_MS = 1_000
const MAX_RETRY_DELAY_MS = 30_000

export function useQueueUpdates(enabled: boolean, onUpdate: () => void) {
  const onUpdateRef = useRef(onUpdate)

  useEffect(() => {
    onUpdateRef.current = onUpdate
  }, [onUpdate])

  useEffect(() => {
    if (!enabled) return

    const refresh = () => onUpdateRef.current()
    let active = true
    let events: EventSource | undefined
    let retryTimer: number | undefined
    let retryDelay = INITIAL_RETRY_DELAY_MS

    const connect = () => {
      if (!active) return

      const source = new EventSource('/api/events/queue')
      events = source
      source.addEventListener('queue.connected', refresh)
      source.addEventListener('queue.updated', refresh)
      source.onopen = () => {
        retryDelay = INITIAL_RETRY_DELAY_MS
      }
      source.onerror = () => {
        // EventSource retries network errors itself, but an HTTP 503 leaves it
        // CLOSED. Recreate only in that terminal state to avoid duplicate streams.
        if (!active || events !== source || source.readyState !== EventSource.CLOSED) return

        source.close()
        events = undefined
        const delay = retryDelay
        retryDelay = Math.min(retryDelay * 2, MAX_RETRY_DELAY_MS)
        retryTimer = window.setTimeout(() => {
          retryTimer = undefined
          connect()
        }, delay)
      }
    }

    connect()

    return () => {
      active = false
      if (retryTimer !== undefined) window.clearTimeout(retryTimer)
      events?.close()
    }
  }, [enabled])
}
