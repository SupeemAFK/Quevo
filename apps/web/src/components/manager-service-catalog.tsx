import { Pause, Play, Plus, Save, Store } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import type { ManagedService } from '@/lib/manager'
import { FeedbackMessage } from './feedback-message'
import { ServiceIcon } from './service-icon'
import { Button } from './ui/button'

type ManagerServiceCatalogProps = {
  branchName: string
  services: ManagedService[]
  busy: boolean
  error: string
  notice: string
  onCreate: (name: string) => void
  onUpdate: (service: ManagedService, name: string, active: boolean) => void
}

export function ManagerServiceCatalog({
  branchName,
  services,
  busy,
  error,
  notice,
  onCreate,
  onUpdate,
}: ManagerServiceCatalogProps) {
  const [newName, setNewName] = useState('')
  const trimmedNewName = newName.trim()

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !trimmedNewName) return
    onCreate(trimmedNewName)
    setNewName('')
  }

  return (
    <section aria-labelledby="catalog-heading" className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b pb-4">
        <div>
          <h2
            className="flex items-center gap-2 text-xl font-semibold tracking-tight"
            id="catalog-heading"
          >
            <Store aria-hidden="true" size={20} />
            Service catalog
          </h2>
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
            Manage the services customers can join in {branchName}. Pausing a service stops new
            joins while existing tickets stay available to finish.
          </p>
        </div>
        <form className="flex w-full gap-2 sm:w-auto" onSubmit={create}>
          <label className="sr-only" htmlFor="new-service-name">
            New service name
          </label>
          <input
            className="min-h-11 min-w-0 flex-1 rounded-md border border-input bg-card px-3 text-sm sm:w-56"
            id="new-service-name"
            maxLength={80}
            onChange={(event) => setNewName(event.target.value)}
            placeholder="Add a bank service"
            value={newName}
          />
          <Button className="min-h-11" disabled={busy || !trimmedNewName} type="submit">
            <Plus aria-hidden="true" />
            Add service
          </Button>
        </form>
      </div>

      {error ? <FeedbackMessage kind="error">{error}</FeedbackMessage> : null}
      {notice ? <FeedbackMessage kind="success">{notice}</FeedbackMessage> : null}

      {services.length === 0 ? (
        <p className="border-y py-5 text-sm text-muted-foreground">
          No services yet. Add the services customers should be able to join.
        </p>
      ) : null}

      <ul className="divide-y">
        {services.map((service) => (
          <li key={`${service.id}:${service.name}:${service.active}`}>
            <ServiceRow busy={busy} onUpdate={onUpdate} service={service} />
          </li>
        ))}
      </ul>
    </section>
  )
}

function ServiceRow({
  service,
  busy,
  onUpdate,
}: {
  service: ManagedService
  busy: boolean
  onUpdate: ManagerServiceCatalogProps['onUpdate']
}) {
  const [name, setName] = useState(service.name)
  const trimmedName = name.trim()

  return (
    <article className="flex flex-wrap items-center justify-between gap-4 py-5">
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-3">
        <ServiceIcon name={name} className="shrink-0 text-muted-foreground" size={18} />
        <div className="min-w-48 flex-1">
          <label className="sr-only" htmlFor={`service-name-${service.id}`}>
            Service name for {service.name}
          </label>
          <input
            className="min-h-10 w-full rounded-md border border-input bg-card px-3 font-semibold"
            id={`service-name-${service.id}`}
            maxLength={80}
            onChange={(event) => setName(event.target.value)}
            value={name}
          />
        </div>
        <span
          className={`inline-flex min-h-8 items-center rounded-full border px-3 text-xs font-semibold uppercase tracking-wide ${
            service.active
              ? 'border-brand-green text-brand-green'
              : 'border-border text-muted-foreground'
          }`}
        >
          {service.active ? 'Active' : 'Paused'}
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          className="min-h-10"
          disabled={busy || !trimmedName}
          onClick={() => onUpdate(service, trimmedName, service.active)}
          variant="outline"
        >
          <Save aria-hidden="true" />
          Save name
        </Button>
        <Button
          className="min-h-10"
          disabled={busy || !trimmedName}
          onClick={() => onUpdate(service, trimmedName, !service.active)}
          variant="outline"
        >
          {service.active ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
          {service.active ? 'Pause service' : 'Activate service'}
        </Button>
      </div>
    </article>
  )
}
