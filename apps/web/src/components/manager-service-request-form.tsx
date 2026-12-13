import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import type { components } from '@/client/api/schema'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  getServiceRequestForm,
  type ManagedService,
  type ServiceRequestFieldInput,
  saveServiceRequestForm,
} from '@/lib/manager'

type ServiceRequestField = components['schemas']['queue.ServiceRequestField']
type DraftField = Omit<ServiceRequestFieldInput, 'options'> & { id: string; choices: string }

const control = 'min-h-11 min-w-0 rounded-md border border-input bg-card px-3 text-sm'

export function ManagerServiceRequestForm({
  managerId,
  branchId,
  services,
}: {
  managerId: string
  branchId: string
  services: ManagedService[]
}) {
  const [serviceId, setServiceId] = useState('')
  const [open, setOpen] = useState(false)
  const formId = services.find((service) => service.id === serviceId)?.id ?? services[0]?.id
  const queryClient = useQueryClient()
  const queryKey = ['manager', managerId, branchId, 'service-request-form', formId]
  const form = useQuery({
    queryKey,
    queryFn: () => getServiceRequestForm({ data: { branchId, serviceId: formId ?? '' } }),
    enabled: open && !!formId,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const save = useMutation({
    mutationFn: (input: { serviceId: string; fields: ServiceRequestFieldInput[] }) =>
      saveServiceRequestForm({ data: { branchId, ...input } }),
    onSuccess: (data, input) => {
      queryClient.setQueryData(
        ['manager', managerId, branchId, 'service-request-form', input.serviceId],
        data,
      )
    },
  })

  return (
    <details
      className="space-y-4 border-t pt-6"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="cursor-pointer text-xl font-semibold">Service request forms</summary>
      {open && formId ? (
        <>
          <label
            className="grid max-w-md gap-1.5 text-sm font-medium"
            htmlFor="request-form-service"
          >
            Request form service
            <Select
              disabled={save.isPending}
              onValueChange={(value) => {
                save.reset()
                setServiceId(value)
              }}
              value={formId}
            >
              <SelectTrigger id="request-form-service">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {services.map((service) => (
                  <SelectItem key={service.id} value={service.id}>
                    {service.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </label>
          {form.isPending ? <LoadingMessage>Loading request form…</LoadingMessage> : null}
          {form.isError ? (
            <div className="space-y-2">
              <FeedbackMessage kind="error">{form.error.message}</FeedbackMessage>
              <Button variant="outline" onClick={() => void form.refetch()}>
                Retry form
              </Button>
            </div>
          ) : null}
          {form.data ? (
            <ServiceFieldEditor
              key={formId}
              fields={form.data.fields}
              busy={save.isPending}
              onEdit={save.reset}
              onSave={(fields) => save.mutate({ serviceId: formId, fields })}
            />
          ) : null}
          {save.isSuccess ? (
            <FeedbackMessage kind="success">Request form saved.</FeedbackMessage>
          ) : null}
          {save.isError ? (
            <FeedbackMessage kind="error">{save.error.message}</FeedbackMessage>
          ) : null}
        </>
      ) : null}
      {open && !formId ? (
        <p className="text-sm text-muted-foreground">
          Add a service to configure its request form.
        </p>
      ) : null}
    </details>
  )
}

function ServiceFieldEditor({
  fields,
  busy,
  onSave,
  onEdit,
}: {
  fields: ServiceRequestField[]
  busy: boolean
  onSave: (fields: ServiceRequestFieldInput[]) => void
  onEdit: () => void
}) {
  const nextId = useRef(0)
  const [draft, setDraft] = useState<DraftField[]>(() =>
    fields.map(({ options, ...field }) => ({ ...field, choices: options?.join('\n') ?? '' })),
  )

  function update(index: number, patch: Partial<DraftField>) {
    onEdit()
    setDraft((current) => current.map((field, i) => (i === index ? { ...field, ...patch } : field)))
  }

  function move(index: number, target: number) {
    if (target < 0 || target >= draft.length) return
    onEdit()
    setDraft((current) => {
      const next = [...current]
      const [field] = next.splice(index, 1)
      if (field) next.splice(target, 0, field)
      return next
    })
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault()
        onSave(
          draft.map(({ label, type, required, choices }) => ({
            label,
            type,
            required,
            options:
              type === 'single_select'
                ? choices
                    .split('\n')
                    .map((choice) => choice.trim())
                    .filter(Boolean)
                : undefined,
          })),
        )
      }}
    >
      <p className="text-sm text-muted-foreground">
        Use up to five questions to help staff prepare. Ask only for information needed for the
        visit.
      </p>
      {draft.map((field, index) => (
        <fieldset className="space-y-3 rounded-lg border p-4" disabled={busy} key={field.id}>
          <legend className="px-1 text-sm font-medium">Question {index + 1}</legend>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1.5 text-sm">
              Question label
              <input
                className={control}
                required
                maxLength={80}
                value={field.label}
                onChange={(event) => update(index, { label: event.target.value })}
              />
            </label>
            <label className="grid gap-1.5 text-sm" htmlFor={`request-form-type-${index}`}>
              Answer type
              <Select
                value={field.type}
                onValueChange={(type) => {
                  if (type === 'single_select' || type === 'short_text' || type === 'long_text') {
                    update(index, { type })
                  }
                }}
              >
                <SelectTrigger id={`request-form-type-${index}`}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="single_select">Single choice</SelectItem>
                  <SelectItem value="short_text">Short text</SelectItem>
                  <SelectItem value="long_text">Long answer</SelectItem>
                </SelectContent>
              </Select>
            </label>
          </div>
          {field.type === 'single_select' ? (
            <label className="grid max-w-lg gap-1.5 text-sm">
              Choices (one per line)
              <textarea
                className={`${control} py-2`}
                required
                rows={3}
                value={field.choices}
                onChange={(event) => update(index, { choices: event.target.value })}
              />
            </label>
          ) : null}
          <label className="flex min-h-11 items-center gap-2 text-sm">
            <input
              className="size-4 accent-brand-green"
              type="checkbox"
              checked={!!field.required}
              onChange={(event) => update(index, { required: event.target.checked })}
            />
            Required
          </label>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={index === 0}
              onClick={() => move(index, index - 1)}
            >
              Move up
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={index === draft.length - 1}
              onClick={() => move(index, index + 1)}
            >
              Move down
            </Button>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                onEdit()
                setDraft((current) => current.filter((_, i) => i !== index))
              }}
            >
              Remove question
            </Button>
          </div>
        </fieldset>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={busy || draft.length >= 5}
          onClick={() => {
            onEdit()
            const id = `new-${nextId.current++}`
            setDraft((current) => [
              ...current,
              { id, label: '', type: 'single_select', required: false, choices: '' },
            ])
          }}
        >
          Add question
        </Button>
        <Button type="submit" disabled={busy}>
          {busy ? 'Saving request form…' : 'Save request form'}
        </Button>
      </div>
    </form>
  )
}
