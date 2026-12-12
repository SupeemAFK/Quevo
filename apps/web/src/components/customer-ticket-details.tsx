import { CalendarDays, MapPin, RefreshCw, Ticket as TicketIcon, XCircle } from 'lucide-react'
import { AnimatePresence, MotionConfig, motion } from 'motion/react'
import { type PointerEvent, useEffect, useState } from 'react'
import type { components } from '@/client/api/schema'
import { usePrefersReducedMotion } from '@/lib/use-prefers-reduced-motion'
import { CustomerCallAlert } from './customer-call-alert'
import { FeedbackMessage, LoadingMessage } from './feedback-message'
import { ServiceIcon } from './service-icon'
import { ServiceRequestAnswers } from './service-request-answers'
import { TicketStatus } from './ticket-status'
import { Button } from './ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle } from './ui/dialog'

type Ticket = components['schemas']['queue.TicketResponse']
type Feedback = { message: string; kind: 'success' | 'error' } | null

type Props = {
  ticket: Ticket
  refreshing: boolean
  feedback: Feedback
  onRefresh: () => void
  cancelling?: boolean
  cancelError?: string
  onCancel?: () => void
}

const statusGuidance: Record<string, string> = {
  WAITING: "You're in the queue. Keep this page open or check back for updates.",
  PENDING: "It's your turn. Please go to the service desk now.",
  OPERATING: 'Your service is in progress. Stay with the operator.',
  COMPLETED: 'Your service is complete.',
  SKIPPED: 'This ticket was skipped. Please speak with the service desk for guidance.',
  NO_SHOW:
    'The service team marked this ticket as no-show. You can join the queue again if you still need service.',
  CANCELLED: 'You cancelled this ticket. You can join the queue again if you still need service.',
}

export function CustomerTicketDetails({
  ticket,
  refreshing,
  feedback,
  onRefresh,
  cancelling = false,
  cancelError = '',
  onCancel,
}: Props) {
  const prefersReducedMotion = usePrefersReducedMotion()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const progress = ticket.status === 'WAITING' ? ticket.queueProgress : undefined
  const currentBusinessDate = progress?.currentBusinessDate !== false
  const guidance = currentBusinessDate
    ? (statusGuidance[ticket.status] ?? 'Refresh this page to check your ticket status again.')
    : 'This ticket belongs to a different business date. Please ask the service desk for help.'

  useEffect(() => {
    if (ticket.status !== 'WAITING') setConfirmOpen(false)
  }, [ticket.status])

  function reflectPointer(event: PointerEvent<HTMLElement>) {
    if (prefersReducedMotion || event.pointerType !== 'mouse') return
    const ticketSurface = event.currentTarget
    const bounds = ticketSurface.getBoundingClientRect()
    const x = (event.clientX - bounds.left) / bounds.width
    const y = (event.clientY - bounds.top) / bounds.height
    ticketSurface.style.setProperty('--ticket-shine-x', `${x * 100}%`)
    ticketSurface.style.setProperty('--ticket-shine-y', `${y * 100}%`)
    ticketSurface.style.setProperty('--ticket-tilt-x', `${(0.5 - y) * 5}deg`)
    ticketSurface.style.setProperty('--ticket-tilt-y', `${(x - 0.5) * 5}deg`)
    ticketSurface.style.setProperty('--ticket-reflection', '1')
  }

  function resetReflection(event: PointerEvent<HTMLElement>) {
    const { style } = event.currentTarget
    style.removeProperty('--ticket-tilt-x')
    style.removeProperty('--ticket-tilt-y')
    style.removeProperty('--ticket-reflection')
  }

  return (
    <MotionConfig reducedMotion="user">
      <div className="space-y-5">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <p className="flex max-w-2xl items-center gap-2 text-sm text-muted-foreground">
            <RefreshCw aria-hidden="true" size={14} />
            Status refreshes every 10 seconds while this page is visible and online.
          </p>
          <Button
            className="min-h-11 px-4"
            disabled={refreshing}
            onClick={() => {
              if (!refreshing) onRefresh()
            }}
            variant="outline"
          >
            <RefreshCw
              aria-hidden="true"
              className={refreshing ? 'animate-spin motion-reduce:animate-none' : undefined}
            />
            {refreshing ? 'Refreshing…' : 'Refresh status'}
          </Button>
        </div>

        {currentBusinessDate ? <CustomerCallAlert key={ticket.id} ticket={ticket} /> : null}

        <section
          aria-labelledby="ticket-number-heading"
          className="ticket-reflective queue-ticket rounded-xl border"
          onPointerCancel={resetReflection}
          onPointerEnter={reflectPointer}
          onPointerLeave={resetReflection}
          onPointerMove={reflectPointer}
        >
          <span aria-hidden="true" className="queue-ticket-notch queue-ticket-notch-start" />
          <span aria-hidden="true" className="queue-ticket-notch queue-ticket-notch-end" />
          <div className="relative z-10 flex items-center justify-between gap-4 px-5 py-4 sm:px-7">
            <span className="flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.18em] text-muted-foreground">
              <TicketIcon aria-hidden="true" className="text-brand-green" size={15} /> Quevo{' '}
              <span aria-hidden="true">·</span> Queue ticket
            </span>
            <span className="font-mono text-xs tabular-nums text-muted-foreground">
              No. {ticket.ticketNumber}
            </span>
          </div>
          <div aria-hidden="true" className="queue-ticket-perforation" />

          <div className="grid md:grid-cols-[minmax(0,1.15fr)_minmax(15rem,0.85fr)]">
            <div className="relative z-10 min-w-0 px-5 py-6 sm:px-7 sm:py-8">
              <p
                className="text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground"
                id="ticket-number-heading"
              >
                Your ticket number
              </p>
              <AnimatePresence initial={false} mode="popLayout">
                <motion.p
                  animate={{ opacity: 1, y: 0 }}
                  className="mt-2 break-words font-mono text-6xl font-semibold tabular-nums tracking-[-0.06em] sm:text-7xl"
                  data-testid="ticket-number"
                  initial={prefersReducedMotion ? false : { opacity: 0, y: 6 }}
                  key={ticket.ticketNumber}
                  transition={{ duration: prefersReducedMotion ? 0 : 0.18, ease: 'easeOut' }}
                >
                  {ticket.ticketNumber}
                </motion.p>
              </AnimatePresence>
              <p className="mt-4 flex items-center gap-2 text-sm font-medium">
                <ServiceIcon
                  name={ticket.serviceName}
                  className="text-muted-foreground"
                  size={15}
                />
                {ticket.serviceName}
              </p>
            </div>

            <div className="ticket-stub relative z-10 min-w-0 px-5 py-5 sm:px-7 md:py-7">
              <p className="text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground">
                Current status
              </p>
              <div className="mt-2">
                <TicketStatus status={ticket.status} />
              </div>
              <AnimatePresence initial={false}>
                <motion.p
                  aria-atomic="true"
                  aria-live={ticket.status === 'PENDING' ? undefined : 'polite'}
                  animate={{ opacity: 1, y: 0 }}
                  className="mt-3 max-w-2xl leading-6"
                  exit={prefersReducedMotion ? undefined : { opacity: 0, y: -4 }}
                  initial={false}
                  key={ticket.status}
                  transition={prefersReducedMotion ? { duration: 0 } : { duration: 0.16 }}
                >
                  {guidance}
                </motion.p>
              </AnimatePresence>

              {progress ? (
                <dl className="mt-5 grid gap-4 border-t pt-4 sm:grid-cols-2">
                  <div>
                    <dt className="text-sm text-muted-foreground">
                      {currentBusinessDate
                        ? 'Queue position'
                        : `Queue position on ${ticket.businessDate}`}
                    </dt>
                    <dd className="mt-1 font-semibold">
                      {currentBusinessDate && progress.position === 1
                        ? 'Next to be called'
                        : progress.position}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-sm text-muted-foreground">Estimated wait</dt>
                    <dd className="mt-1">
                      <span className="font-semibold">
                        {currentBusinessDate && progress.estimateAvailable
                          ? `About ${progress.estimatedWaitMinutes} min`
                          : 'Unavailable'}
                      </span>
                      {currentBusinessDate ? (
                        <p className="mt-1 text-sm text-muted-foreground">
                          {currentBusinessDate && progress.estimateAvailable
                            ? 'Based on recent service times. The actual wait may vary.'
                            : 'There are too few recent completed visits to estimate your wait.'}
                        </p>
                      ) : null}
                    </dd>
                  </div>
                </dl>
              ) : null}
              <div className="mt-5 border-t pt-4">
                <p className="text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground">
                  Queue
                </p>
                <p className="mt-1 truncate text-sm font-medium">{ticket.queueName || 'Queue'}</p>
              </div>
            </div>
          </div>

          <div aria-hidden="true" className="queue-ticket-perforation" />
          <dl className="relative z-10 grid grid-cols-1 gap-4 px-5 py-4 text-sm sm:grid-cols-2 sm:px-7">
            <div>
              <dt className="flex items-center gap-1.5 text-muted-foreground">
                <MapPin aria-hidden="true" size={14} /> Branch
              </dt>
              <dd className="mt-1 font-medium">{ticket.branchName}</dd>
            </div>
            <div>
              <dt className="flex items-center gap-1.5 text-muted-foreground">
                <CalendarDays aria-hidden="true" size={14} /> Business date
              </dt>
              <dd className="mt-1 font-medium">{ticket.businessDate}</dd>
            </div>
          </dl>
        </section>

        {onCancel && ticket.status === 'WAITING' ? (
          <div className="border-t pt-4">
            <p className="text-sm text-muted-foreground">No longer need service?</p>
            <Button
              className="mt-2 min-h-11 px-4"
              onClick={() => setConfirmOpen(true)}
              variant="outline"
            >
              <XCircle aria-hidden="true" />
              Leave queue
            </Button>
          </div>
        ) : null}

        {refreshing ? <LoadingMessage>Refreshing ticket status…</LoadingMessage> : null}
        <ServiceRequestAnswers answers={ticket.requestAnswers} />
        {feedback ? (
          <FeedbackMessage kind={feedback.kind}>{feedback.message}</FeedbackMessage>
        ) : null}

        <Dialog
          onOpenChange={(open) => {
            if (open || cancelling) return
            setConfirmOpen(false)
          }}
          open={confirmOpen}
        >
          <DialogContent>
            <div>
              <DialogTitle>Leave this queue?</DialogTitle>
              <DialogDescription className="mt-2">
                Ticket {ticket.ticketNumber} will be cancelled and you will lose your place in line.
                You can join the queue again if you still need service.
              </DialogDescription>
            </div>
            {cancelError ? <FeedbackMessage kind="error">{cancelError}</FeedbackMessage> : null}
            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
              <DialogClose asChild>
                <Button disabled={cancelling} variant="outline">
                  Keep waiting
                </Button>
              </DialogClose>
              <Button
                disabled={cancelling}
                onClick={() => {
                  if (!cancelling) onCancel?.()
                }}
                variant="destructive"
              >
                {cancelling ? 'Cancelling…' : 'Cancel ticket'}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      </div>
    </MotionConfig>
  )
}
