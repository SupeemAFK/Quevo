import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { ArrowRightLeft, Inbox, PanelsTopLeft, RefreshCw, X } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import { AuthenticatedShell } from '@/components/authenticated-shell'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { OperatorQueue } from '@/components/operator-queue'
import { OperatorServiceNavigation } from '@/components/operator-service-navigation'
import { PageHeading } from '@/components/page-heading'
import { TicketDocuments } from '@/components/ticket-documents'
import { TicketHistory } from '@/components/ticket-history'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getCurrentUser } from '@/lib/auth'
import { automaticRefreshOptions } from '@/lib/automatic-refresh'
import {
  callNext,
  handoffCandidatesOptions,
  handoffOperatorTicket,
  operatorQueueOptions,
  operatorQueuesOptions,
  updateOperatorTicket,
} from '@/lib/operator-queue'
import { applyOperatorQueueMutation } from '@/lib/operator-queue-state'
import { usePageActivity } from '@/lib/use-page-activity'
import { useQueueUpdates } from '@/lib/use-queue-updates'

type Action = 'call-next' | 'start' | 'complete' | 'skip' | 'no-show'

function queueKey(queue: { branchId: string; queueId: string }) {
  return `${queue.branchId}:${queue.queueId}`
}

export const Route = createFileRoute('/operator')({
  beforeLoad: async () => {
    const user = await getCurrentUser()
    if (!user) throw redirect({ to: '/login' })
    if (user.role !== 'OPERATOR') throw redirect({ to: '/' })
    return { user }
  },
  component: OperatorPage,
})

function OperatorPage() {
  const { user } = Route.useRouteContext()
  const queryClient = useQueryClient()
  const pageActive = usePageActivity()
  const queues = useQuery({
    ...operatorQueuesOptions(user.id),
    ...automaticRefreshOptions(pageActive),
  })
  const queuePanelRef = useRef<HTMLDivElement>(null)
  const [selectedQueueID, setSelectedQueueID] = useState('')
  const [message, setMessage] = useState('')
  const [refreshing, setRefreshing] = useState(false)
  const [handoffTicketID, setHandoffTicketID] = useState('')
  const [historyTicketID, setHistoryTicketID] = useState('')
  const [recipientOperatorID, setRecipientOperatorID] = useState('')
  const refreshOperatorQueues = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: operatorQueuesOptions(user.id).queryKey })
    void queryClient.invalidateQueries({ queryKey: ['operator', user.id, 'queue'] })
  }, [queryClient, user.id])
  useQueueUpdates(pageActive, refreshOperatorQueues)
  const selected =
    queues.data?.find((queue) => queueKey(queue) === selectedQueueID) ?? queues.data?.[0]
  const currentQueue = queues.data?.find((queue) => queue.hasCurrentTicket)
  const currentQueueElsewhere =
    selected && currentQueue && queueKey(currentQueue) !== queueKey(selected) ? currentQueue : null
  const multipleQueues = (queues.data?.length ?? 0) > 1
  const queue = useQuery({
    ...operatorQueueOptions(user.id, selected?.branchId ?? '', selected?.queueId ?? ''),
    ...automaticRefreshOptions(pageActive),
  })
  const handoffCandidates = useQuery(handoffCandidatesOptions(user.id, handoffTicketID))

  async function refresh() {
    setMessage('')
    setRefreshing(true)
    try {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: operatorQueuesOptions(user.id).queryKey }),
        queryClient.invalidateQueries({ queryKey: ['operator', user.id, 'queue'] }),
      ])
    } finally {
      setRefreshing(false)
    }
  }

  function refreshInBackground() {
    void queryClient.invalidateQueries({ queryKey: operatorQueuesOptions(user.id).queryKey })
    void queryClient.invalidateQueries({ queryKey: ['operator', user.id, 'queue'] })
  }

  const command = useMutation({
    mutationFn: async (action: Action) => {
      if (!selected) throw new Error('Choose a queue first.')
      if (action === 'call-next') {
        const ticket = await callNext({
          data: { branchId: selected.branchId, queueId: selected.queueId },
        })
        return { selected, ticket }
      }
      if (!queue.data?.current) throw new Error('Refresh the queue to see your current ticket.')
      const ticket = await updateOperatorTicket({
        data: { action, ticketId: queue.data.current.id },
      })
      return { selected, ticket }
    },
    onMutate: () => setMessage(''),
    onSuccess: ({ selected: targetQueue, ticket }, action) => {
      const detailKey = operatorQueueOptions(
        user.id,
        targetQueue.branchId,
        targetQueue.queueId,
      ).queryKey
      queryClient.setQueryData(detailKey, (current) =>
        applyOperatorQueueMutation(current, ticket, action),
      )
      refreshInBackground()
      if (selected && queueKey(selected) !== queueKey(targetQueue)) return
      setMessage(
        action === 'call-next'
          ? ticket
            ? `Ticket ${ticket.ticketNumber} called.`
            : 'No customers are waiting.'
          : action === 'start'
            ? 'Service started.'
            : action === 'complete'
              ? 'Service completed.'
              : action === 'skip'
                ? 'Ticket skipped.'
                : 'Ticket marked no-show.',
      )
    },
    onError: () => {
      refreshInBackground()
    },
  })

  const handoffCommand = useMutation({
    mutationFn: async (recipientID: string) => {
      if (!handoffTicketID) throw new Error('Choose a current ticket to transfer.')
      return handoffOperatorTicket({
        data: { ticketId: handoffTicketID, recipientOperatorId: recipientID },
      })
    },
    onMutate: () => setMessage(''),
    onSuccess: async (ticket, selectedRecipientID) => {
      const recipient = handoffCandidates.data?.find(
        (candidate) => candidate.id === selectedRecipientID,
      )
      setHandoffTicketID('')
      setRecipientOperatorID('')
      await refresh()
      setMessage(
        `Ticket ${ticket.ticketNumber} transferred${recipient ? ` to ${recipient.displayName}` : ''}.`,
      )
    },
    onError: async () => {
      await refresh()
    },
  })

  function selectQueue(id: string) {
    setSelectedQueueID(id)
    setMessage('')
    command.reset()
    handoffCommand.reset()
    setHandoffTicketID('')
    setRecipientOperatorID('')
  }

  function openHandoff(ticketID: string) {
    handoffCommand.reset()
    setRecipientOperatorID('')
    setHandoffTicketID(ticketID)
  }

  return (
    <AuthenticatedShell currentSection="operator" user={user}>
      <div className="space-y-8">
        <header>
          <PageHeading className="flex items-center gap-3 text-3xl font-semibold tracking-tight">
            <PanelsTopLeft aria-hidden="true" size={26} />
            Operator queue
          </PageHeading>
          <p className="mt-2 max-w-2xl text-muted-foreground">
            Call the next customer, manage the service in progress, and follow the waiting order.
          </p>
        </header>

        {queues.isRefetchError ? (
          <FeedbackMessage kind="error">
            Could not sync your assigned queues. Showing the last saved view; use Refresh to retry.
          </FeedbackMessage>
        ) : null}

        {queues.isPending ? (
          <LoadingMessage>Loading your queues…</LoadingMessage>
        ) : queues.data === undefined ? (
          <div className="space-y-4">
            <FeedbackMessage kind="error">
              {queues.error?.message ?? 'Could not load your queues. Please try again.'}
            </FeedbackMessage>
            <Button
              className="min-h-11 px-4"
              disabled={queues.isFetching}
              variant="outline"
              onClick={() => {
                if (!queues.isFetching) void queues.refetch()
              }}
            >
              <RefreshCw
                aria-hidden="true"
                className={
                  queues.isFetching ? 'animate-spin motion-reduce:animate-none' : undefined
                }
              />
              {queues.isFetching ? 'Retrying…' : 'Try again'}
            </Button>
          </div>
        ) : queues.data.length === 0 ? (
          <section className="border-y py-5">
            <h2 className="flex items-center gap-2 font-semibold">
              <Inbox aria-hidden="true" size={18} />
              No assigned queues
            </h2>
            <p className="mt-1 text-sm text-muted-foreground">
              No queues are assigned to you. Contact your branch administrator for access.
            </p>
          </section>
        ) : (
          <div
            className={
              multipleQueues
                ? 'grid min-w-0 gap-7 lg:grid-cols-[minmax(13rem,16rem)_minmax(0,1fr)]'
                : 'min-w-0'
            }
          >
            {multipleQueues && selected ? (
              <OperatorServiceNavigation
                onSelect={(item) => selectQueue(queueKey(item))}
                queues={queues.data}
                selectedQueueKey={queueKey(selected)}
              />
            ) : null}

            <div className="min-w-0" ref={queuePanelRef} tabIndex={-1}>
              {queue.isPending ? (
                <LoadingMessage>Loading queue…</LoadingMessage>
              ) : queue.data === undefined ? (
                <div className="space-y-4">
                  <FeedbackMessage kind="error">
                    {queue.error?.message ?? 'Could not load this queue. Please try again.'}
                  </FeedbackMessage>
                  <Button
                    className="min-h-11 px-4"
                    disabled={queue.isFetching}
                    variant="outline"
                    onClick={() => {
                      if (!queue.isFetching) void queue.refetch()
                    }}
                  >
                    <RefreshCw
                      aria-hidden="true"
                      className={
                        queue.isFetching ? 'animate-spin motion-reduce:animate-none' : undefined
                      }
                    />
                    {queue.isFetching ? 'Retrying…' : 'Try again'}
                  </Button>
                </div>
              ) : queue.data ? (
                <OperatorQueue
                  detail={queue.data}
                  busy={command.isPending}
                  refreshing={refreshing}
                  pendingAction={command.isPending ? (command.variables ?? null) : null}
                  message={message}
                  currentTicketElsewhere={
                    currentQueueElsewhere
                      ? {
                          queueLabel: `${currentQueueElsewhere.serviceName} · ${currentQueueElsewhere.queueName} · ${currentQueueElsewhere.branchName}`,
                          onOpen: () => {
                            selectQueue(queueKey(currentQueueElsewhere))
                            queuePanelRef.current?.focus()
                          },
                        }
                      : undefined
                  }
                  ticketDocuments={
                    queue.data.current ? (
                      <TicketDocuments ticketId={queue.data.current.id} userId={user.id} />
                    ) : null
                  }
                  ticketHistory={
                    queue.data.current ? (
                      <details
                        key={queue.data.current.id}
                        className="mt-4 space-y-3"
                        onToggle={(event) =>
                          setHistoryTicketID(
                            event.currentTarget.open ? (queue.data?.current?.id ?? '') : '',
                          )
                        }
                      >
                        <summary className="cursor-pointer text-sm font-medium">
                          Ticket status history
                        </summary>
                        {historyTicketID === queue.data.current.id ? (
                          <TicketHistory
                            key={historyTicketID}
                            scope="operator"
                            ticketId={historyTicketID}
                            status={queue.data.current.status}
                            userId={user.id}
                          />
                        ) : null}
                      </details>
                    ) : null
                  }
                  error={
                    command.error
                      ? `${command.error.message} Refresh the queue and try again.`
                      : queue.isRefetchError
                        ? 'Could not sync the latest queue. Showing the last saved queue; use Refresh to retry.'
                        : ''
                  }
                  onAction={(action) => command.mutate(action)}
                  onHandoff={() => {
                    if (queue.data.current) openHandoff(queue.data.current.id)
                  }}
                  onRefresh={() => {
                    command.reset()
                    void refresh()
                  }}
                />
              ) : null}
            </div>
          </div>
        )}
      </div>
      <Dialog
        open={Boolean(handoffTicketID)}
        onOpenChange={(open) => {
          if (open || handoffCommand.isPending) return
          setHandoffTicketID('')
          setRecipientOperatorID('')
          handoffCommand.reset()
        }}
      >
        <DialogContent>
          <header className="relative pr-10">
            <DialogTitle>Transfer ticket</DialogTitle>
            <DialogDescription className="mt-2">
              Ticket{' '}
              {queue.data?.current?.id === handoffTicketID ? queue.data.current.ticketNumber : ''}{' '}
              will keep its status and timing. Choose an available operator authorized for this
              service.
            </DialogDescription>
            <DialogClose asChild>
              <Button
                aria-label="Close transfer dialog"
                className="absolute -right-2 -top-2"
                disabled={handoffCommand.isPending}
                size="icon-sm"
                variant="ghost"
              >
                <X aria-hidden="true" />
              </Button>
            </DialogClose>
          </header>

          {handoffCandidates.isPending ? (
            <LoadingMessage>Loading available operators…</LoadingMessage>
          ) : handoffCandidates.isError ? (
            <div className="space-y-3">
              <FeedbackMessage kind="error">{handoffCandidates.error.message}</FeedbackMessage>
              <Button
                disabled={handoffCandidates.isFetching}
                variant="outline"
                onClick={() => void handoffCandidates.refetch()}
              >
                <RefreshCw
                  aria-hidden="true"
                  className={
                    handoffCandidates.isFetching
                      ? 'animate-spin motion-reduce:animate-none'
                      : undefined
                  }
                />
                {handoffCandidates.isFetching ? 'Retrying…' : 'Retry operator list'}
              </Button>
            </div>
          ) : handoffCandidates.data.length === 0 ? (
            <p className="rounded-md border px-4 py-3 text-sm text-muted-foreground" role="status">
              No other authorized operator is available for this service right now.
            </p>
          ) : (
            <form
              className="space-y-5"
              onSubmit={(event) => {
                event.preventDefault()
                if (recipientOperatorID && !handoffCommand.isPending) {
                  handoffCommand.mutate(recipientOperatorID)
                }
              }}
            >
              <div className="space-y-2">
                <label className="text-sm font-medium" htmlFor="handoff-recipient">
                  Available operator
                </label>
                <Select
                  disabled={handoffCommand.isPending}
                  onValueChange={setRecipientOperatorID}
                  required
                  value={recipientOperatorID}
                >
                  <SelectTrigger id="handoff-recipient">
                    <SelectValue placeholder="Select an operator" />
                  </SelectTrigger>
                  <SelectContent>
                    {handoffCandidates.data.map((candidate) => (
                      <SelectItem key={candidate.id} value={candidate.id}>
                        {candidate.displayName}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {handoffCommand.error ? (
                <FeedbackMessage kind="error">{handoffCommand.error.message}</FeedbackMessage>
              ) : null}

              <footer className="flex flex-col-reverse justify-end gap-2 border-t pt-4 sm:flex-row">
                <DialogClose asChild>
                  <Button disabled={handoffCommand.isPending} type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button disabled={!recipientOperatorID || handoffCommand.isPending} type="submit">
                  <ArrowRightLeft aria-hidden="true" />
                  {handoffCommand.isPending ? 'Transferring…' : 'Transfer ticket'}
                </Button>
              </footer>
            </form>
          )}
        </DialogContent>
      </Dialog>
    </AuthenticatedShell>
  )
}
