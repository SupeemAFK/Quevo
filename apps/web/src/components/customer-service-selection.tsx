import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  Check,
  ChevronRight,
  Layers3,
  LoaderCircle,
  MapPin,
  Store,
  Ticket,
  TicketCheck,
} from 'lucide-react'
import { AnimatePresence, MotionConfig, motion } from 'motion/react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import type { components } from '@/client/api/schema'
import { FeedbackMessage, LoadingMessage } from './feedback-message'
import { ServiceIcon } from './service-icon'
import { SupportingDocumentPicker, validateSupportingDocuments } from './supporting-document-picker'
import { TicketStatus, ticketStatusLabel } from './ticket-status'
import { Button } from './ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select'

type ServiceOption = components['schemas']['queue.ServiceResponse']
type QueueOption = components['schemas']['queue.ServiceQueueResponse']
type ActiveTicket = components['schemas']['queue.TicketResponse']
type JoinSelection = {
  service: ServiceOption
  queueId?: string
  requestAnswers?: Record<string, string>
  files?: File[]
}

const NO_ANSWER_VALUE = '__quevo_no_answer__'
const REQUEST_OPTION_VALUE_PREFIX = '__quevo_option_'

function requestOptionValue(index: number) {
  return `${REQUEST_OPTION_VALUE_PREFIX}${index}__`
}

type CustomerServiceSelectionProps = {
  services: ServiceOption[]
  activeTickets: ActiveTicket[]
  joining: boolean
  error: string
  onJoin: (selection: JoinSelection) => void
}

export function CustomerServiceSelection({
  services,
  activeTickets,
  joining,
  error,
  onJoin,
}: CustomerServiceSelectionProps) {
  const [selectedServiceID, setSelectedServiceID] = useState('')
  const [selectedQueueID, setSelectedQueueID] = useState('')
  const [selectionError, setSelectionError] = useState('')
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const joinStartedRef = useRef(false)
  const supportingDocumentsButtonRef = useRef<HTMLButtonElement>(null)
  const singleService = services.length === 1 ? services[0] : undefined
  const selectedService =
    services.find((service) => service.id === selectedServiceID) ?? singleService
  const hasActiveTicket = activeTickets.length > 0
  const selectedQueue: QueueOption | undefined =
    selectedService?.queues.find((queue) => queue.id === selectedQueueID) ??
    selectedService?.queues.find((queue) => !queue.paused)

  useEffect(() => {
    if (!joining) joinStartedRef.current = false
  }, [joining])

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (joining || hasActiveTicket || joinStartedRef.current) return
    if (!selectedService || !selectedQueue) {
      setSelectionError(
        selectedService
          ? 'This service has no active queues right now.'
          : 'Select a service before joining the queue.',
      )
      return
    }
    if (selectedQueue.paused) {
      setSelectionError('This queue is paused. Choose another queue or try again later.')
      return
    }
    setSelectionError('')
    const form = event.currentTarget
    const data = new FormData(form)
    const requestAnswers: Record<string, string> = {}
    const errors: Record<string, string> = {}
    for (const field of selectedService.requestFields ?? []) {
      const submittedValue = String(data.get(field.id) ?? '').trim()
      const options = field.options?.filter(Boolean) ?? []
      const selectedOptionIndex =
        field.type === 'single_select'
          ? options.findIndex((_, index) => submittedValue === requestOptionValue(index))
          : -1
      const value =
        field.type === 'single_select'
          ? submittedValue === NO_ANSWER_VALUE
            ? ''
            : selectedOptionIndex >= 0
              ? options[selectedOptionIndex]
              : submittedValue
          : submittedValue
      const maxLength = field.type === 'long_text' ? 1000 : 200
      if (!value && field.required) {
        errors[field.id] = 'Answer this question to continue.'
      } else if (value && field.type === 'single_select' && !field.options?.includes(value)) {
        errors[field.id] = 'Choose an available option.'
      } else if (Array.from(value).length > maxLength) {
        errors[field.id] = `Use ${maxLength.toLocaleString('en-US')} characters or fewer.`
      } else if (value) {
        requestAnswers[field.id] = value
      }
    }
    setFieldErrors(errors)
    const firstInvalid = Object.keys(errors)[0]
    if (firstInvalid) {
      const control = document.getElementById(firstInvalid)
      if (control instanceof HTMLElement) control.focus()
      return
    }
    const files = data
      .getAll('documents')
      .filter((part): part is File => part instanceof File && !!part.name)
    if (selectedService.documentGuidance) {
      const documentError = validateSupportingDocuments(files)
      if (documentError) {
        setSelectionError(documentError)
        supportingDocumentsButtonRef.current?.focus()
        return
      }
    }
    joinStartedRef.current = true
    onJoin({
      service: selectedService,
      queueId: selectedQueue.id,
      ...(Object.keys(requestAnswers).length ? { requestAnswers } : {}),
      ...(files.length ? { files } : {}),
    })
  }

  return (
    <MotionConfig reducedMotion="user">
      <div className="space-y-9">
        {activeTickets.length > 0 ? (
          <section aria-labelledby="active-tickets-heading" className="border-b pb-7">
            <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
              <h2
                className="inline-flex items-center gap-2 text-lg font-semibold tracking-tight"
                id="active-tickets-heading"
              >
                <TicketCheck aria-hidden="true" size={19} />
                Your active tickets
              </h2>
              <p className="text-sm text-muted-foreground">
                Return to a ticket to view its status.
              </p>
            </div>
            <ul className="divide-y border-y">
              <AnimatePresence initial={false}>
                {activeTickets.map((ticket) => (
                  <motion.li
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -4 }}
                    initial={{ opacity: 0, y: 4 }}
                    key={ticket.id}
                    layout
                    transition={{ duration: 0.18, ease: 'easeOut' }}
                  >
                    <Link
                      aria-label={`View ticket ${ticket.ticketNumber} (${ticket.serviceName} at ${ticket.branchName}). Status: ${ticketStatusLabel(ticket.status)}`}
                      className="group flex min-h-16 flex-wrap items-center justify-between gap-x-5 gap-y-2 py-3 focus-visible:outline"
                      params={{ ticketId: ticket.id }}
                      to="/tickets/$ticketId"
                    >
                      <span className="flex min-w-0 items-center gap-3">
                        <Ticket
                          aria-hidden="true"
                          className="shrink-0 text-muted-foreground"
                          size={18}
                        />
                        <span className="font-mono text-lg font-semibold tabular-nums">
                          {ticket.ticketNumber}
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate text-sm font-medium">
                            {ticket.serviceName}
                          </span>
                          <span className="mt-0.5 flex items-center gap-1 truncate text-sm text-muted-foreground">
                            <MapPin aria-hidden="true" size={13} />
                            {ticket.branchName}
                          </span>
                        </span>
                      </span>
                      <span className="flex items-center gap-3">
                        <TicketStatus status={ticket.status} />
                        <ChevronRight
                          aria-hidden="true"
                          className="shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 group-hover:text-foreground"
                          size={18}
                        />
                      </span>
                    </Link>
                  </motion.li>
                ))}
              </AnimatePresence>
            </ul>
          </section>
        ) : null}

        {hasActiveTicket ? (
          <p className="border-l-2 border-border pl-3 text-sm text-muted-foreground" role="status">
            {activeTickets.length === 1
              ? 'Your active ticket must be completed, skipped, cancelled, or marked as a no-show before you can join another service.'
              : 'Your active tickets must be completed, skipped, cancelled, or marked as no-shows before you can join another service.'}
          </p>
        ) : null}

        <form className="space-y-6" onSubmit={submit}>
          {services.length === 0 ? (
            <section aria-labelledby="services-empty-heading" className="border-y py-5">
              <h2
                className="inline-flex items-center gap-2 font-semibold"
                id="services-empty-heading"
              >
                <Store aria-hidden="true" size={18} />
                No active services
              </h2>
              <p className="mt-1 text-sm text-muted-foreground">
                No active services are available right now. Check again later.
              </p>
            </section>
          ) : singleService ? (
            <fieldset className="border-y py-5">
              <legend className="mb-3 text-sm font-medium text-muted-foreground">
                Active service
              </legend>
              <p className="flex items-center gap-2 text-xl font-semibold tracking-tight">
                <ServiceIcon name={singleService.name} size={19} />
                {singleService.name}
              </p>
              <p className="mt-1 flex items-center gap-1.5 text-sm text-muted-foreground">
                <MapPin aria-hidden="true" size={14} />
                {singleService.branchName}
              </p>
            </fieldset>
          ) : (
            <fieldset
              className="space-y-2 disabled:opacity-60"
              disabled={joining || hasActiveTicket}
            >
              <legend className="mb-3 text-base font-semibold">Choose a service</legend>
              <div className="grid gap-2">
                {services.map((service) => {
                  const selected = selectedService?.id === service.id
                  return (
                    <motion.label
                      className={`group/service flex min-h-20 cursor-pointer items-center gap-4 rounded-lg border bg-card px-4 py-4 transition-[border-color,box-shadow,transform] hover:border-foreground/40 hover:shadow-sm focus-within:outline focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-ring ${selected ? 'border-brand-green shadow-[inset_3px_0_0_var(--brand-green)]' : 'border-border'}`}
                      htmlFor={`service-${service.id}`}
                      key={service.id}
                      layout
                      transition={{ duration: 0.18, ease: 'easeOut' }}
                      whileHover={{ y: -1 }}
                      whileTap={{ scale: 0.995 }}
                    >
                      <input
                        checked={selected}
                        className="size-5 shrink-0 accent-brand-green"
                        id={`service-${service.id}`}
                        name="service"
                        onChange={() => {
                          setSelectedServiceID(service.id)
                          setSelectedQueueID('')
                          setFieldErrors({})
                          setSelectionError('')
                        }}
                        type="radio"
                      />
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-2 truncate font-semibold">
                          <ServiceIcon
                            name={service.name}
                            className="shrink-0 text-muted-foreground"
                            size={17}
                          />
                          {service.name}
                        </span>
                        <span className="mt-1 flex items-center gap-1.5 truncate text-sm text-muted-foreground">
                          <MapPin aria-hidden="true" size={13} />
                          {service.branchName}
                        </span>
                      </span>
                      <span className="shrink-0 text-right text-sm">
                        {selected ? (
                          <span className="inline-flex items-center gap-1 font-medium text-brand-green">
                            <Check aria-hidden="true" size={15} />
                            <span>Selected</span>
                          </span>
                        ) : null}
                      </span>
                    </motion.label>
                  )
                })}
              </div>
            </fieldset>
          )}

          {selectedService?.queues && selectedService.queues.length > 1 ? (
            <fieldset
              className="space-y-2 disabled:opacity-60"
              disabled={joining || hasActiveTicket}
            >
              <legend className="mb-3 text-base font-semibold">Choose a queue</legend>
              <div className="grid gap-2">
                {selectedService.queues.map((queue) => {
                  const selected = selectedQueue?.id === queue.id
                  return (
                    <motion.label
                      className={`flex min-h-14 cursor-pointer items-center gap-4 rounded-lg border bg-card px-4 py-3 transition-[border-color,box-shadow] hover:border-foreground/40 hover:shadow-sm focus-within:outline focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-ring ${selected ? 'border-brand-green shadow-[inset_3px_0_0_var(--brand-green)]' : 'border-border'}`}
                      htmlFor={`queue-${queue.id}`}
                      key={queue.id}
                      layout
                      transition={{ duration: 0.18, ease: 'easeOut' }}
                    >
                      <input
                        checked={selected}
                        className="size-5 shrink-0 accent-brand-green"
                        id={`queue-${queue.id}`}
                        name="queue"
                        disabled={queue.paused}
                        onChange={() => {
                          setSelectedQueueID(queue.id)
                          setSelectionError('')
                        }}
                        type="radio"
                      />
                      <span className="flex min-w-0 flex-1 items-center gap-2 font-medium">
                        <Layers3
                          aria-hidden="true"
                          className="shrink-0 text-muted-foreground"
                          size={17}
                        />
                        <span className="min-w-0 break-words">
                          {queue.name}
                          {queue.paused ? (
                            <span className="block text-sm font-normal text-muted-foreground">
                              Paused for new tickets. {queue.pauseReason}
                            </span>
                          ) : null}
                        </span>
                      </span>
                      {selected ? (
                        <span className="inline-flex items-center gap-1 text-sm font-medium text-brand-green">
                          <Check aria-hidden="true" size={15} />
                          Selected
                        </span>
                      ) : null}
                    </motion.label>
                  )
                })}
              </div>
            </fieldset>
          ) : selectedQueue ? (
            <p className="text-sm text-muted-foreground">
              Queue: <span className="font-medium text-foreground">{selectedQueue.name}</span>
            </p>
          ) : selectedService?.queues[0]?.paused ? (
            <p className="text-sm text-muted-foreground">
              {selectedService.queues[0].name} is paused for new tickets.{' '}
              {selectedService.queues[0].pauseReason}
            </p>
          ) : selectedService ? (
            <p className="text-sm text-muted-foreground">
              This service has no active queues right now.
            </p>
          ) : null}

          {selectedService?.requestFields?.length ? (
            <fieldset
              className="space-y-4 border-y py-4 disabled:opacity-60"
              disabled={joining || hasActiveTicket}
            >
              <legend className="px-1 font-semibold">Request details</legend>
              <p className="text-sm text-muted-foreground" id="request-privacy">
                Keep your answers brief. Leave out account or card numbers, PINs, identity numbers,
                income details, and other sensitive information.
              </p>
              {selectedService.requestFields.map((field) => {
                const error = fieldErrors[field.id]
                const props = {
                  className: 'min-h-11 rounded-md border border-input bg-card px-3 text-sm',
                  id: field.id,
                  name: field.id,
                  'aria-required': field.required,
                  'aria-invalid': !!error,
                  'aria-describedby': error
                    ? `${field.id}-error request-privacy`
                    : 'request-privacy',
                  onChange: () => setFieldErrors((current) => ({ ...current, [field.id]: '' })),
                }
                return (
                  <div className="grid max-w-xl gap-1.5" key={field.id}>
                    <label className="text-sm font-medium" htmlFor={field.id}>
                      {field.label}
                      {field.required ? ' (required)' : ' (optional)'}
                    </label>
                    {field.type === 'single_select' ? (
                      <Select
                        defaultValue=""
                        name={field.id}
                        onValueChange={() =>
                          setFieldErrors((current) => ({ ...current, [field.id]: '' }))
                        }
                      >
                        <SelectTrigger
                          aria-required={field.required}
                          aria-invalid={!!error}
                          aria-describedby={props['aria-describedby']}
                          disabled={joining || hasActiveTicket}
                          id={field.id}
                        >
                          <SelectValue placeholder="Choose an option" />
                        </SelectTrigger>
                        <SelectContent>
                          {!field.required ? (
                            <SelectItem value={NO_ANSWER_VALUE}>No answer</SelectItem>
                          ) : null}
                          {field.options?.filter(Boolean).map((option, index) => (
                            <SelectItem value={requestOptionValue(index)} key={option}>
                              {option}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    ) : field.type === 'long_text' ? (
                      <textarea {...props} className={`${props.className} py-2`} rows={4} />
                    ) : (
                      <input {...props} type="text" autoComplete="off" />
                    )}
                    {error ? (
                      <p
                        id={`${field.id}-error`}
                        role="alert"
                        className="text-sm text-status-danger"
                      >
                        {error}
                      </p>
                    ) : null}
                  </div>
                )
              })}
            </fieldset>
          ) : null}
          {selectedService?.documentGuidance ? (
            <SupportingDocumentPicker
              key={selectedService.id}
              guidance={selectedService.documentGuidance}
              disabled={joining || hasActiveTicket}
              buttonRef={supportingDocumentsButtonRef}
            />
          ) : null}
          {joining ? <LoadingMessage>Joining queue…</LoadingMessage> : null}
          {selectionError ? <FeedbackMessage kind="error">{selectionError}</FeedbackMessage> : null}
          {error ? <FeedbackMessage kind="error">{error}</FeedbackMessage> : null}
          {services.length > 1 && !selectedService ? (
            <p className="text-sm text-muted-foreground">
              Choose an available service to continue.
            </p>
          ) : null}
          <Button
            className="min-h-12 w-full px-5 sm:w-auto"
            disabled={joining || hasActiveTicket || !selectedQueue || selectedQueue.paused}
            type="submit"
          >
            {joining ? 'Joining queue…' : 'Join queue'}
            {joining ? (
              <LoaderCircle
                aria-hidden="true"
                className="animate-spin motion-reduce:animate-none"
              />
            ) : (
              <ArrowRight aria-hidden="true" />
            )}
          </Button>
        </form>
      </div>
    </MotionConfig>
  )
}
