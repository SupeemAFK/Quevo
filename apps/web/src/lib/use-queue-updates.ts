import { useEffect, useRef } from 'react'

export function useQueueUpdates(enabled: boolean, onUpdate: () => void) {
  const onUpdateRef = useRef(onUpdate)

  useEffect(() => {
    onUpdateRef.current = onUpdate
  }, [onUpdate])

  useEffect(() => {
    if (!enabled) return

    const events = new EventSource('/api/events/queue')
    const refresh = () => onUpdateRef.current()
    events.addEventListener('queue.connected', refresh)
    events.addEventListener('queue.updated', refresh)

    return () => events.close()
  }, [enabled])
}
