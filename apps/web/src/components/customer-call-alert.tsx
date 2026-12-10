import { Bell } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { components } from '@/client/api/schema'
import { Button } from './ui/button'

type Ticket = Pick<
  components['schemas']['queue.TicketResponse'],
  'id' | 'queueName' | 'status' | 'ticketNumber'
>

export function CustomerCallAlert({ ticket }: { ticket: Ticket }) {
  const { id, queueName, status, ticketNumber } = ticket
  const [announced, setAnnounced] = useState(false)
  const [soundEnabled, setSoundEnabled] = useState(false)
  const [preferenceNotice, setPreferenceNotice] = useState('')
  const recorded = useRef(false)
  const audio = useRef<AudioContext | null>(null)
  const desktop = useRef<Notification | null>(null)
  const shown = announced && status === 'PENDING'

  useEffect(() => {
    if (status !== 'PENDING' || recorded.current) return
    recorded.current = true
    try {
      const key = `quevo:ticket-called:${id}`
      if (sessionStorage.getItem(key)) return
      sessionStorage.setItem(key, '1')
    } catch {
      // shortcut: deduplication is limited to this page when session storage is unavailable.
    }

    setAnnounced(true)
    if (audio.current?.state === 'running') {
      const context = audio.current
      const tone = context.createOscillator()
      const gain = context.createGain()
      tone.frequency.value = 660
      gain.gain.setValueAtTime(0.12, context.currentTime)
      gain.gain.exponentialRampToValueAtTime(0.001, context.currentTime + 0.3)
      tone.connect(gain).connect(context.destination)
      tone.start()
      tone.stop(context.currentTime + 0.3)
    }
    try {
      if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return
      const notification = new Notification(`Ticket ${ticketNumber} called`, {
        body: queueName,
        tag: id,
      })
      notification.onclick = () => {
        window.focus()
        notification.close()
      }
      desktop.current = notification
    } catch {
      // Some browsers expose the API without supporting page notifications.
    }
  }, [id, queueName, status, ticketNumber])

  useEffect(() => {
    if (!shown) return
    const previousTitle = document.title
    const callTitle = `Ticket ${ticketNumber} called | ${previousTitle}`
    function updateTitle() {
      if (document.hidden) document.title = callTitle
      else if (document.title === callTitle) document.title = previousTitle
    }
    updateTitle()
    document.addEventListener('visibilitychange', updateTitle)
    return () => {
      document.removeEventListener('visibilitychange', updateTitle)
      if (document.title === callTitle) document.title = previousTitle
      desktop.current?.close()
    }
  }, [shown, ticketNumber])

  useEffect(
    () => () => {
      void audio.current?.close().catch(() => {})
      audio.current = null
    },
    [],
  )

  async function enableNotifications() {
    try {
      const permission =
        typeof Notification === 'undefined' ? 'unsupported' : await Notification.requestPermission()
      setPreferenceNotice(
        permission === 'granted'
          ? 'Browser notifications enabled.'
          : 'Browser notifications are unavailable. Call alerts will still appear on this page.',
      )
    } catch {
      setPreferenceNotice(
        'Browser notifications are unavailable. Call alerts will still appear on this page.',
      )
    }
  }

  async function toggleSound() {
    if (audio.current) {
      const context = audio.current
      audio.current = null
      setSoundEnabled(false)
      await context.close().catch(() => {})
      return
    }
    try {
      const context = new AudioContext()
      audio.current = context
      await context.resume()
      if (audio.current === context) setSoundEnabled(true)
    } catch {
      const context = audio.current
      audio.current = null
      void context?.close().catch(() => {})
      setPreferenceNotice('Call sound is unavailable. Call alerts will still appear on this page.')
    }
  }

  if (shown) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-brand-green bg-card p-4">
        <div role="alert" aria-atomic="true">
          <p className="flex items-center gap-2 font-semibold">
            <Bell aria-hidden="true" size={18} />
            Ticket {ticketNumber} called
          </p>
          <p className="mt-1 text-sm">Please go to the service desk for {queueName}.</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="outline">
            <a href="#ticket-number-heading">View ticket</a>
          </Button>
          <Button variant="ghost" onClick={() => setAnnounced(false)}>
            Dismiss call alert
          </Button>
        </div>
      </div>
    )
  }
  if (status !== 'WAITING') return null
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" onClick={() => void enableNotifications()}>
          Enable browser notifications
        </Button>
        <Button variant="outline" aria-pressed={soundEnabled} onClick={() => void toggleSound()}>
          Call sound {soundEnabled ? 'on' : 'off'}
        </Button>
      </div>
      {preferenceNotice ? (
        <p role="status" className="text-sm text-muted-foreground">
          {preferenceNotice}
        </p>
      ) : null}
    </div>
  )
}
