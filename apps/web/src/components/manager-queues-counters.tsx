import { Layers, Pause, Play, Plus, Save, Users } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import type { ManagedService, ManagerCounter, ManagerOperator, ManagerQueue } from '@/lib/manager'
import { FeedbackMessage } from './feedback-message'
import { QueueJoinControl } from './queue-join-control'
import { Button } from './ui/button'

export type ManagerQueuesCountersProps = {
  branchName: string
  branchTimezone: string
  onSetJoinControl: (
    queue: ManagerQueue,
    paused: boolean,
    reason?: string,
    resumeLocalAt?: string,
  ) => void
  services: ManagedService[]
  queues: ManagerQueue[]
  counters: ManagerCounter[]
  operators: ManagerOperator[]
  busy: boolean
  error: string
  notice: string
  onCreateQueue: (serviceId: string, name: string) => void
  onUpdateQueue: (queue: ManagerQueue, name: string, active: boolean) => void
  onSetQueueOperators: (queue: ManagerQueue, operatorIds: string[]) => void
  onCreateCounter: (name: string) => void
  onUpdateCounter: (counter: ManagerCounter, name: string, active: boolean) => void
  onSetCounterAssignments: (
    counter: ManagerCounter,
    queueIds: string[],
    operatorIds: string[],
  ) => void
}

export function ManagerQueuesCounters({
  branchName,
  branchTimezone,
  onSetJoinControl,
  services,
  queues,
  counters,
  operators,
  busy,
  error,
  notice,
  onCreateQueue,
  onUpdateQueue,
  onSetQueueOperators,
  onCreateCounter,
  onUpdateCounter,
  onSetCounterAssignments,
}: ManagerQueuesCountersProps) {
  const activeServiceNames = new Map(services.map((service) => [service.id, service.name]))
  const activeQueues = queues.filter((queue) => activeServiceNames.has(queue.serviceId))

  return (
    <div className="space-y-8">
      <section aria-labelledby="queues-heading" className="space-y-5">
        <div className="border-b pb-4">
          <h2
            className="flex items-center gap-2 text-xl font-semibold tracking-tight"
            id="queues-heading"
          >
            <Layers aria-hidden="true" size={20} />
            Queues
          </h2>
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
            Each service keeps a main queue. Add branch-scoped queues per service in {branchName}.
            Pausing a queue blocks new joins while existing tickets stay available.
          </p>
        </div>

        {error ? <FeedbackMessage kind="error">{error}</FeedbackMessage> : null}
        {notice ? <FeedbackMessage kind="success">{notice}</FeedbackMessage> : null}

        {services.length === 0 ? (
          <p className="border-y py-5 text-sm text-muted-foreground">
            Add a service first, then configure its queues.
          </p>
        ) : null}

        <div className="space-y-6">
          {services.map((service) => (
            <ServiceQueues
              key={service.id}
              branchTimezone={branchTimezone}
              onSetJoinControl={onSetJoinControl}
              busy={busy}
              onCreateQueue={onCreateQueue}
              onSetQueueOperators={onSetQueueOperators}
              onUpdateQueue={onUpdateQueue}
              operators={operators}
              queues={activeQueues.filter((queue) => queue.serviceId === service.id)}
              service={service}
            />
          ))}
        </div>
      </section>

      <CountersSection
        busy={busy}
        counters={counters}
        onCreateCounter={onCreateCounter}
        onSetCounterAssignments={onSetCounterAssignments}
        onUpdateCounter={onUpdateCounter}
        operators={operators}
        queues={activeQueues}
      />
    </div>
  )
}

function ServiceQueues({
  service,
  branchTimezone,
  onSetJoinControl,
  queues,
  operators,
  busy,
  onCreateQueue,
  onUpdateQueue,
  onSetQueueOperators,
}: {
  service: ManagedService
  branchTimezone: string
  onSetJoinControl: ManagerQueuesCountersProps['onSetJoinControl']
  queues: ManagerQueue[]
  operators: ManagerOperator[]
  busy: boolean
  onCreateQueue: ManagerQueuesCountersProps['onCreateQueue']
  onUpdateQueue: ManagerQueuesCountersProps['onUpdateQueue']
  onSetQueueOperators: ManagerQueuesCountersProps['onSetQueueOperators']
}) {
  const [newName, setNewName] = useState('')
  const trimmed = newName.trim()

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !trimmed) return
    onCreateQueue(service.id, trimmed)
    setNewName('')
  }

  return (
    <section aria-label={`Queues for ${service.name}`} className="rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h3 className="font-semibold">{service.name}</h3>
        <form className="flex w-full gap-2 sm:w-auto" onSubmit={create}>
          <label className="sr-only" htmlFor={`new-queue-${service.id}`}>
            New queue name for {service.name}
          </label>
          <input
            className="min-h-11 min-w-0 flex-1 rounded-md border border-input bg-card px-3 text-sm sm:w-48"
            id={`new-queue-${service.id}`}
            maxLength={80}
            onChange={(event) => setNewName(event.target.value)}
            placeholder="Add a queue"
            value={newName}
          />
          <Button className="min-h-11" disabled={busy || !trimmed} type="submit">
            <Plus aria-hidden="true" />
            Add queue
          </Button>
        </form>
      </div>

      <ul className="mt-3 divide-y">
        {queues.map((queue) => (
          <li
            key={`${queue.id}:${queue.name}:${queue.active}:${queue.paused}:${queue.operatorIds.join(',')}`}
          >
            <QueueRow
              busy={busy}
              onSetQueueOperators={onSetQueueOperators}
              onUpdateQueue={onUpdateQueue}
              operators={operators}
              queue={queue}
            />
            <QueueJoinControl
              busy={busy}
              onSave={(paused, reason, resumeLocalAt) =>
                onSetJoinControl(queue, paused, reason, resumeLocalAt)
              }
              queue={queue}
              timezone={branchTimezone}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

function QueueRow({
  queue,
  operators,
  busy,
  onUpdateQueue,
  onSetQueueOperators,
}: {
  queue: ManagerQueue
  operators: ManagerOperator[]
  busy: boolean
  onUpdateQueue: ManagerQueuesCountersProps['onUpdateQueue']
  onSetQueueOperators: ManagerQueuesCountersProps['onSetQueueOperators']
}) {
  const [name, setName] = useState(queue.name)
  const [assigning, setAssigning] = useState(false)
  const [selectedOperators, setSelectedOperators] = useState<string[]>(queue.operatorIds)
  const trimmed = name.trim()

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !trimmed) return
    onUpdateQueue(queue, trimmed, queue.active)
  }

  return (
    <div className="space-y-3 py-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <form className="flex min-w-0 flex-1 items-end gap-2" onSubmit={save}>
          <label className="grid min-w-0 flex-1 gap-1 text-sm font-medium">
            Queue name for {queue.name}
            <input
              className="min-h-11 rounded-md border border-input bg-card px-3 text-sm"
              maxLength={80}
              onChange={(event) => setName(event.target.value)}
              value={name}
            />
          </label>
          <Button
            className="min-h-11"
            disabled={busy || !trimmed || trimmed === queue.name}
            type="submit"
            variant="outline"
          >
            <Save aria-hidden="true" />
            Rename
          </Button>
        </form>
        <div className="flex items-center gap-2">
          <span className="rounded-full border px-2.5 py-1 text-xs font-semibold uppercase tracking-wide">
            {queue.active ? 'Enabled' : 'Disabled'}
          </span>
          <Button
            className="min-h-11"
            disabled={busy}
            onClick={() => onUpdateQueue(queue, queue.name, !queue.active)}
            type="button"
            variant="outline"
          >
            {queue.active ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
            {queue.active ? 'Disable queue' : 'Enable queue'}
          </Button>
          <Button
            aria-expanded={assigning}
            className="min-h-11"
            disabled={busy}
            onClick={() => setAssigning((value) => !value)}
            type="button"
            variant="outline"
          >
            <Users aria-hidden="true" />
            Operators ({queue.operatorIds.length})
          </Button>
        </div>
      </div>

      {assigning ? (
        <fieldset className="rounded-md border bg-muted/30 p-3">
          <legend className="px-1 text-sm font-medium">Assigned operators for {queue.name}</legend>
          {operators.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No operators are available in this branch.
            </p>
          ) : (
            <ul className="grid gap-1 sm:grid-cols-2">
              {operators.map((operator) => (
                <li key={operator.id}>
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      checked={selectedOperators.includes(operator.id)}
                      onChange={(event) =>
                        setSelectedOperators((current) =>
                          event.target.checked
                            ? [...current, operator.id]
                            : current.filter((id) => id !== operator.id),
                        )
                      }
                      type="checkbox"
                    />
                    {operator.displayName}
                  </label>
                </li>
              ))}
            </ul>
          )}
          <Button
            className="mt-2 min-h-11"
            disabled={busy}
            onClick={() => {
              onSetQueueOperators(queue, selectedOperators)
              setAssigning(false)
            }}
            type="button"
          >
            Save operators
          </Button>
        </fieldset>
      ) : null}
    </div>
  )
}

function CountersSection({
  counters,
  queues,
  operators,
  busy,
  onCreateCounter,
  onUpdateCounter,
  onSetCounterAssignments,
}: {
  counters: ManagerCounter[]
  queues: ManagerQueue[]
  operators: ManagerOperator[]
  busy: boolean
  onCreateCounter: ManagerQueuesCountersProps['onCreateCounter']
  onUpdateCounter: ManagerQueuesCountersProps['onUpdateCounter']
  onSetCounterAssignments: ManagerQueuesCountersProps['onSetCounterAssignments']
}) {
  const [newName, setNewName] = useState('')
  const trimmed = newName.trim()

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !trimmed) return
    onCreateCounter(trimmed)
    setNewName('')
  }

  return (
    <section aria-labelledby="counters-heading" className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b pb-4">
        <div>
          <h2
            className="flex items-center gap-2 text-xl font-semibold tracking-tight"
            id="counters-heading"
          >
            <Users aria-hidden="true" size={20} />
            Counters
          </h2>
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
            Staff counters across one or more queues. Assigned operators process tickets at the
            counter; pausing a counter removes its grants without touching in-flight tickets.
          </p>
        </div>
        <form className="flex w-full gap-2 sm:w-auto" onSubmit={create}>
          <label className="sr-only" htmlFor="new-counter-name">
            New counter name
          </label>
          <input
            className="min-h-11 min-w-0 flex-1 rounded-md border border-input bg-card px-3 text-sm sm:w-56"
            id="new-counter-name"
            maxLength={80}
            onChange={(event) => setNewName(event.target.value)}
            placeholder="Add a counter"
            value={newName}
          />
          <Button className="min-h-11" disabled={busy || !trimmed} type="submit">
            <Plus aria-hidden="true" />
            Add counter
          </Button>
        </form>
      </div>

      {counters.length === 0 ? (
        <p className="border-y py-5 text-sm text-muted-foreground">
          No counters yet. Add a counter to staff queues.
        </p>
      ) : null}

      <ul className="divide-y">
        {counters.map((counter) => (
          <li
            key={`${counter.id}:${counter.name}:${counter.active}:${counter.queueIds.join(',')}:${counter.operatorIds.join(',')}`}
          >
            <CounterRow
              busy={busy}
              counter={counter}
              onSetCounterAssignments={onSetCounterAssignments}
              onUpdateCounter={onUpdateCounter}
              operators={operators}
              queues={queues}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

function CounterRow({
  counter,
  queues,
  operators,
  busy,
  onUpdateCounter,
  onSetCounterAssignments,
}: {
  counter: ManagerCounter
  queues: ManagerQueue[]
  operators: ManagerOperator[]
  busy: boolean
  onUpdateCounter: ManagerQueuesCountersProps['onUpdateCounter']
  onSetCounterAssignments: ManagerQueuesCountersProps['onSetCounterAssignments']
}) {
  const [name, setName] = useState(counter.name)
  const [assigning, setAssigning] = useState(false)
  const [selectedQueues, setSelectedQueues] = useState<string[]>(counter.queueIds)
  const [selectedOperators, setSelectedOperators] = useState<string[]>(counter.operatorIds)
  const trimmed = name.trim()

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !trimmed) return
    onUpdateCounter(counter, trimmed, counter.active)
  }

  return (
    <div className="space-y-3 py-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <form className="flex min-w-0 flex-1 items-end gap-2" onSubmit={save}>
          <label className="grid min-w-0 flex-1 gap-1 text-sm font-medium">
            Counter name for {counter.name}
            <input
              className="min-h-11 rounded-md border border-input bg-card px-3 text-sm"
              maxLength={80}
              onChange={(event) => setName(event.target.value)}
              value={name}
            />
          </label>
          <Button
            className="min-h-11"
            disabled={busy || !trimmed || trimmed === counter.name}
            type="submit"
            variant="outline"
          >
            <Save aria-hidden="true" />
            Rename
          </Button>
        </form>
        <div className="flex items-center gap-2">
          <span className="rounded-full border px-2.5 py-1 text-xs font-semibold uppercase tracking-wide">
            {counter.active ? 'Active' : 'Paused'}
          </span>
          <Button
            className="min-h-11"
            disabled={busy}
            onClick={() => onUpdateCounter(counter, counter.name, !counter.active)}
            type="button"
            variant="outline"
          >
            {counter.active ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
            {counter.active ? 'Pause counter' : 'Activate counter'}
          </Button>
          <Button
            aria-expanded={assigning}
            className="min-h-11"
            disabled={busy}
            onClick={() => setAssigning((value) => !value)}
            type="button"
            variant="outline"
          >
            Assignments
          </Button>
        </div>
      </div>

      {assigning ? (
        <fieldset className="grid gap-3 rounded-md border bg-muted/30 p-3 sm:grid-cols-2">
          <legend className="px-1 text-sm font-medium">Assignments for {counter.name}</legend>
          <div>
            <p className="text-sm font-medium">Queues served</p>
            {queues.length === 0 ? (
              <p className="text-sm text-muted-foreground">No queues available.</p>
            ) : (
              <ul className="grid gap-1">
                {queues.map((queue) => (
                  <li key={queue.id}>
                    <label className="flex items-center gap-2 text-sm">
                      <input
                        checked={selectedQueues.includes(queue.id)}
                        onChange={(event) =>
                          setSelectedQueues((current) =>
                            event.target.checked
                              ? [...current, queue.id]
                              : current.filter((id) => id !== queue.id),
                          )
                        }
                        type="checkbox"
                      />
                      {queue.name}
                    </label>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div>
            <p className="text-sm font-medium">Assigned operators</p>
            {operators.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No operators are available in this branch.
              </p>
            ) : (
              <ul className="grid gap-1">
                {operators.map((operator) => (
                  <li key={operator.id}>
                    <label className="flex items-center gap-2 text-sm">
                      <input
                        checked={selectedOperators.includes(operator.id)}
                        onChange={(event) =>
                          setSelectedOperators((current) =>
                            event.target.checked
                              ? [...current, operator.id]
                              : current.filter((id) => id !== operator.id),
                          )
                        }
                        type="checkbox"
                      />
                      {operator.displayName}
                    </label>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <Button
            className="min-h-11 sm:col-span-2"
            disabled={busy}
            onClick={() => {
              onSetCounterAssignments(counter, selectedQueues, selectedOperators)
              setAssigning(false)
            }}
            type="button"
          >
            Save assignments
          </Button>
        </fieldset>
      ) : null}
    </div>
  )
}
