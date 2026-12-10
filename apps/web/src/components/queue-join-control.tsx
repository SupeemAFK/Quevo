import type { FormEvent } from 'react'
import type { ManagerQueue } from '@/lib/manager'
import { Button } from './ui/button'

type Props = {
  queue: ManagerQueue
  timezone: string
  busy: boolean
  onSave: (paused: boolean, reason?: string, resumeLocalAt?: string) => void
}

export function QueueJoinControl({ queue, timezone, busy, onSave }: Props) {
  function pause(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const fields = new FormData(event.currentTarget)
    onSave(true, String(fields.get('reason') ?? '').trim(), String(fields.get('resume') ?? ''))
  }

  return (
    <div className="pb-3">
      {queue.paused ? (
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex-1 text-sm">
            <p className="font-medium">New joins paused</p>
            {queue.pauseReason ? <p className="break-words">{queue.pauseReason}</p> : null}
            {queue.resumeAt ? (
              <p className="text-muted-foreground">
                Resumes {new Date(queue.resumeAt).toLocaleString(undefined, { timeZone: timezone })}{' '}
                ({timezone})
              </p>
            ) : null}
          </div>
          <Button disabled={busy} onClick={() => onSave(false)} type="button" variant="outline">
            Resume new joins
          </Button>
        </div>
      ) : queue.active ? (
        <details>
          <summary className="flex min-h-11 cursor-pointer items-center font-medium underline-offset-4 hover:underline">
            Pause new joins
          </summary>
          <form className="grid gap-3 rounded-md border p-3" onSubmit={pause}>
            <p className="text-sm text-muted-foreground">Staff can still serve existing tickets.</p>
            <label className="grid gap-1 text-sm font-medium">
              Reason shown to customers (optional)
              <input
                name="reason"
                maxLength={200}
                className="min-h-11 rounded-md border border-input bg-card px-3"
              />
            </label>
            <label className="grid gap-1 text-sm font-medium">
              Resume at ({timezone}, optional)
              <input
                name="resume"
                type="datetime-local"
                className="min-h-11 min-w-0 rounded-md border border-input bg-card px-3"
              />
            </label>
            <Button className="justify-self-start" type="submit" disabled={busy}>
              Pause new joins
            </Button>
          </form>
        </details>
      ) : null}
    </div>
  )
}
