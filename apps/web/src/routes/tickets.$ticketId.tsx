import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, redirect } from '@tanstack/react-router'
import { ArrowLeft, RefreshCw, Ticket } from 'lucide-react'
import { useCallback, useState } from 'react'
import { AuthenticatedShell } from '@/components/authenticated-shell'
import { CustomerTicketDetails } from '@/components/customer-ticket-details'
import { CustomerTicketFeedback } from '@/components/customer-ticket-feedback'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { PageHeading } from '@/components/page-heading'
import { TicketDocuments } from '@/components/ticket-documents'
import { Button } from '@/components/ui/button'
import { getCurrentUser } from '@/lib/auth'
import { automaticRefreshOptions } from '@/lib/automatic-refresh'
import {
  cancelCustomerTicket,
  customerQueueOptions,
  customerTicketOptions,
} from '@/lib/customer-queue'
import { usePageActivity } from '@/lib/use-page-activity'
import { useQueueUpdates } from '@/lib/use-queue-updates'

export const Route = createFileRoute('/tickets/$ticketId')({
  component: CustomerTicketPage,
  beforeLoad: async () => {
    const user = await getCurrentUser()
    if (!user) throw redirect({ to: '/login' })
    if (user.role !== 'CUSTOMER') throw redirect({ to: '/' })
    return { user }
  },
})

function CustomerTicketPage() {
  const { user } = Route.useRouteContext()
  const { ticketId } = Route.useParams()
  const [feedback, setFeedback] = useState<{ message: string; kind: 'success' | 'error' } | null>(
    null,
  )
  const pageActive = usePageActivity()
  const ticketQuery = useQuery({
    ...customerTicketOptions(user.id, ticketId),
    ...automaticRefreshOptions(pageActive),
  })
  const queryClient = useQueryClient()
  const refreshQueueState = useCallback(() => {
    void queryClient.invalidateQueries({
      queryKey: customerTicketOptions(user.id, ticketId).queryKey,
    })
    void queryClient.invalidateQueries({ queryKey: customerQueueOptions(user.id).queryKey })
  }, [queryClient, ticketId, user.id])
  useQueueUpdates(pageActive, refreshQueueState)
  const cancelMutation = useMutation({
    mutationFn: (id: string) => cancelCustomerTicket({ data: id }),
    onSuccess: async (cancelled) => {
      queryClient.setQueryData(customerTicketOptions(user.id, cancelled.id).queryKey, cancelled)
      setFeedback({ message: 'Ticket cancelled.', kind: 'success' })
      await queryClient.invalidateQueries({ queryKey: customerQueueOptions(user.id).queryKey })
    },
  })
  const ticket = ticketQuery.data

  async function refreshStatus() {
    if (ticketQuery.isFetching) return
    setFeedback(null)
    const result = await ticketQuery.refetch()
    if (result.isSuccess) setFeedback({ message: 'Ticket status updated.', kind: 'success' })
  }

  return (
    <AuthenticatedShell currentSection="customer" user={user}>
      <section className="mx-auto max-w-4xl p-0 sm:p-2">
        <header className="mb-7">
          <Link
            className="mb-4 inline-flex min-h-11 items-center gap-2 rounded-md text-sm font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:outline"
            to="/customer"
          >
            <ArrowLeft aria-hidden="true" size={16} />
            Back to services
          </Link>
          <p className="mb-3 text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground">
            Customer
          </p>
          <PageHeading className="flex items-center gap-3 text-3xl font-semibold tracking-tight">
            <Ticket aria-hidden="true" size={25} />
            Your ticket
          </PageHeading>
        </header>

        {ticketQuery.isPending ? (
          <LoadingMessage>Loading your ticket…</LoadingMessage>
        ) : ticket ? (
          <div className="space-y-5">
            <CustomerTicketDetails
              cancelError={cancelMutation.error?.message ?? ''}
              cancelling={cancelMutation.isPending}
              feedback={
                ticketQuery.isRefetchError
                  ? {
                      message:
                        'Could not sync the latest status. Showing your last saved ticket; try refreshing again.',
                      kind: 'error',
                    }
                  : feedback
              }
              onCancel={() => {
                if (cancelMutation.isPending) return
                cancelMutation.reset()
                setFeedback(null)
                cancelMutation.mutate(ticket.id)
              }}
              onRefresh={() => void refreshStatus()}
              refreshing={ticketQuery.isFetching}
              ticket={ticket}
            />
            <TicketDocuments ticketId={ticket.id} userId={user.id} />
            <CustomerTicketFeedback
              key={ticket.id}
              ticket={ticket}
              onSubmitted={() =>
                queryClient.invalidateQueries({
                  queryKey: customerTicketOptions(user.id, ticket.id).queryKey,
                })
              }
            />
          </div>
        ) : ticketQuery.isError ? (
          <div className="my-6 space-y-4">
            <FeedbackMessage kind="error">{ticketQuery.error.message}</FeedbackMessage>
            <Button
              aria-disabled={ticketQuery.isFetching}
              className="min-h-11 px-4 aria-disabled:pointer-events-none aria-disabled:opacity-50"
              onClick={() => void refreshStatus()}
              variant="outline"
            >
              <RefreshCw
                aria-hidden="true"
                className={
                  ticketQuery.isFetching ? 'animate-spin motion-reduce:animate-none' : undefined
                }
              />
              {ticketQuery.isFetching ? 'Refreshing…' : 'Try again'}
            </Button>
          </div>
        ) : null}
      </section>
    </AuthenticatedShell>
  )
}
