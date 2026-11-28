import { Plus } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import type { ManagerQueue } from '@/lib/manager'

type Props = {
  serviceName: string
  queues: ManagerQueue[]
  busy: boolean
  onCreate: (name: string) => void
  onRename: (queueId: string, name: string) => void
  onToggle: (queue: ManagerQueue, name: string) => void
}

export function ManagerQueueList({
  serviceName,
  queues,
  busy,
  onCreate,
  onRename,
  onToggle,
}: Props) {
  const [name, setName] = useState('')

  return (
    <div className="space-y-3">
      {queues.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No queues yet. Add at least one queue customers can join.
        </p>
      ) : null}
      {queues.map((queue) => (
        <QueueRow
          busy={busy}
          key={queue.id}
          onRename={onRename}
          onToggle={onToggle}
          queue={queue}
        />
      ))}
      <form
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          if (name.trim()) {
            onCreate(name.trim())
            setName('')
          }
        }}
      >
        <input
          aria-label={`New queue for ${serviceName}`}
          className="min-h-10 min-w-0 flex-1 rounded-md border border-input bg-card px-3 text-sm"
          maxLength={80}
          onChange={(event) => setName(event.target.value)}
          placeholder="Add queue"
          value={name}
        />
        <Button className="min-h-10" disabled={busy || !name.trim()} variant="outline">
          <Plus aria-hidden="true" /> Add queue
        </Button>
      </form>
    </div>
  )
}

function QueueRow({
  queue,
  busy,
  onRename,
  onToggle,
}: {
  queue: ManagerQueue
  busy: boolean
  onRename: (queueId: string, name: string) => void
  onToggle: (queue: ManagerQueue, name: string) => void
}) {
  const [name, setName] = useState(queue.name)
  const trimmed = name.trim()

  return (
    <div className="flex flex-wrap items-center gap-2">
      <label className="sr-only" htmlFor={`queue-name-${queue.id}`}>
        Queue name
      </label>
      <input
        className="min-h-9 min-w-32 flex-1 rounded-md border border-input bg-card px-3 text-sm"
        id={`queue-name-${queue.id}`}
        maxLength={80}
        onChange={(event) => setName(event.target.value)}
        value={name}
      />
      <span
        className={`text-xs font-medium ${queue.active ? 'text-brand-green' : 'text-muted-foreground'}`}
      >
        {queue.active ? 'Active' : 'Paused'}
      </span>
      <Button
        className="min-h-9"
        disabled={busy || !trimmed || trimmed === queue.name}
        onClick={() => onRename(queue.id, trimmed)}
        variant="outline"
      >
        Save name
      </Button>
      <Button
        className="min-h-9"
        disabled={busy || !trimmed}
        onClick={() => onToggle(queue, trimmed)}
        variant="outline"
      >
        {queue.active ? 'Pause' : 'Activate'}
      </Button>
    </div>
  )
}
