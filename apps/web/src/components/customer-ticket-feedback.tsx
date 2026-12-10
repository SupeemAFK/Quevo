import { useMutation } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import type { components } from '@/client/api/schema'
import { submitTicketFeedback } from '@/lib/customer-queue'
import { FeedbackMessage } from './feedback-message'
import { Button } from './ui/button'

type Ticket = components['schemas']['queue.TicketResponse']

export function CustomerTicketFeedback({
  ticket,
  onSubmitted,
}: {
  ticket: Ticket
  onSubmitted: () => Promise<unknown>
}) {
  const [rating, setRating] = useState(0)
  const feedback = useMutation({
    mutationFn: (data: { rating: number; comment?: string }) =>
      submitTicketFeedback({ data: { ticketId: ticket.id, ...data } }),
    onSuccess: async () => {
      await onSubmitted()
    },
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (feedback.isPending || !rating) return
    const comment = String(new FormData(event.currentTarget).get('comment') ?? '').trim()
    feedback.mutate({ rating, comment })
  }

  if (ticket.status !== 'COMPLETED' || !ticket.feedbackState) return null
  return (
    <section
      aria-labelledby="ticket-feedback-heading"
      className="space-y-3 rounded-xl border bg-card p-5 sm:p-6"
    >
      <h2 id="ticket-feedback-heading" className="text-lg font-semibold">
        Rate your visit
      </h2>
      {ticket.feedbackState === 'submitted' || feedback.isSuccess ? (
        <FeedbackMessage kind="success">Thanks for sharing your feedback.</FeedbackMessage>
      ) : ticket.feedbackState === 'closed' ? (
        <p className="text-sm text-muted-foreground">
          The feedback window for this visit has closed.
        </p>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          <fieldset className="flex flex-wrap gap-2" disabled={feedback.isPending}>
            <legend className="mb-2 text-sm">
              Choose a rating from 1 to 5, with 5 being the best.
            </legend>
            {[1, 2, 3, 4, 5].map((value) => (
              <label
                key={value}
                className="flex min-h-11 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-sm hover:bg-muted"
              >
                <input
                  type="radio"
                  name="rating"
                  checked={value === rating}
                  onChange={() => setRating(value)}
                  required
                  className="accent-brand-green"
                />
                {value}
              </label>
            ))}
          </fieldset>
          <label className="grid gap-1 text-sm font-medium">
            Comment (optional)
            <textarea
              name="comment"
              maxLength={500}
              rows={3}
              disabled={feedback.isPending}
              aria-describedby="ticket-feedback-privacy"
              className="rounded-md border border-input bg-card p-2"
            />
          </label>
          <p className="text-sm text-muted-foreground" id="ticket-feedback-privacy">
            Keep your comment about the visit. Leave out names, contact information, and financial
            details.
          </p>
          {feedback.isError ? (
            <FeedbackMessage kind="error">{feedback.error.message}</FeedbackMessage>
          ) : null}
          <Button type="submit" disabled={!rating || feedback.isPending}>
            {feedback.isPending ? 'Submitting…' : 'Submit feedback'}
          </Button>
        </form>
      )}
    </section>
  )
}
