import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { ticketStatusLabel } from '@/components/ticket-status'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getHistoryTickets, getTicketHistory } from '@/lib/manager'

const pageSize = 20

export function TicketHistory({
  scope,
  userId,
  ticketId,
  status,
}: {
  scope: 'manager' | 'operator'
  userId: string
  ticketId: string
  status?: string
}) {
  const [offset, setOffset] = useState(0)
  const history = useQuery({
    queryKey: [scope, userId, 'ticket-history', ticketId, status, offset],
    queryFn: () => getTicketHistory({ data: { scope, ticketId, limit: pageSize, offset } }),
    retry: false,
  })
  if (history.isPending) return <LoadingMessage>Loading ticket history…</LoadingMessage>
  if (history.isError) {
    return (
      <div className="space-y-2">
        <FeedbackMessage kind="error">{history.error.message}</FeedbackMessage>
        <Button variant="outline" onClick={() => void history.refetch()}>
          Retry history
        </Button>
      </div>
    )
  }
  if (!history.data.items.length) {
    return (
      <p className="text-sm text-muted-foreground">
        No status changes were recorded for this ticket.
      </p>
    )
  }

  return (
    <div className="space-y-3">
      {offset === 0 && history.data.items[0]?.fromStatus ? (
        <p className="text-sm text-muted-foreground">
          This ticket has a partial history. Earlier changes were not recorded.
        </p>
      ) : null}
      <ol className="divide-y border-y text-sm">
        {history.data.items.map((event) => (
          <li className="space-y-1 py-2" key={event.id}>
            <p className="font-medium">
              {event.fromStatus ? `${ticketStatusLabel(event.fromStatus)} → ` : 'Joined · '}
              {ticketStatusLabel(event.toStatus)}
            </p>
            <p className="text-muted-foreground">
              <time dateTime={event.occurredAt}>{new Date(event.occurredAt).toLocaleString()}</time>
              {event.actorId ? (
                <span className="block break-all">Actor ID {event.actorId}</span>
              ) : null}
            </p>
          </li>
        ))}
      </ol>
      <HistoryPagination
        offset={offset}
        hasMore={offset + pageSize < (history.data.total ?? 0)}
        onPage={setOffset}
        label="history"
      />
    </div>
  )
}

function HistoryPagination({
  offset,
  hasMore,
  onPage,
  label,
}: {
  offset: number
  hasMore: boolean
  onPage: (offset: number) => void
  label: string
}) {
  return offset > 0 || hasMore ? (
    <div className="flex flex-wrap gap-2">
      <Button variant="outline" disabled={!offset} onClick={() => onPage(offset - pageSize)}>
        Previous {label} page
      </Button>
      <Button variant="outline" disabled={!hasMore} onClick={() => onPage(offset + pageSize)}>
        Next {label} page
      </Button>
    </div>
  ) : null
}

export function ManagerTicketHistory({
  managerId,
  branchId,
}: {
  managerId: string
  branchId: string
}) {
  const [offset, setOffset] = useState(0)
  const [ticketId, setTicketId] = useState('')
  const [open, setOpen] = useState(false)
  const tickets = useQuery({
    queryKey: ['manager', managerId, branchId, 'history-tickets', offset],
    queryFn: () => getHistoryTickets({ data: { branchId, limit: pageSize, offset } }),
    enabled: open,
    retry: false,
  })
  const selectedTicket = tickets.data?.items.find((ticket) => ticket.id === ticketId)

  return (
    <details
      className="space-y-4 border-t pt-6"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="cursor-pointer text-xl font-semibold">Ticket status history</summary>
      {open && tickets.isPending ? <LoadingMessage>Loading branch tickets…</LoadingMessage> : null}
      {open && tickets.isError ? (
        <div className="space-y-2">
          <FeedbackMessage kind="error">{tickets.error.message}</FeedbackMessage>
          <Button variant="outline" onClick={() => void tickets.refetch()}>
            Retry tickets
          </Button>
        </div>
      ) : null}
      {open && tickets.data ? (
        <>
          {tickets.data.items.length ? (
            <label
              className="grid max-w-xl gap-1.5 text-sm font-medium"
              htmlFor="ticket-history-selection"
            >
              Ticket to review
              <Select onValueChange={setTicketId} value={selectedTicket?.id ?? ''}>
                <SelectTrigger className="min-w-0" id="ticket-history-selection">
                  <SelectValue placeholder="Select a ticket" />
                </SelectTrigger>
                <SelectContent>
                  {tickets.data.items.map((ticket) => (
                    <SelectItem key={ticket.id} value={ticket.id}>
                      {ticket.ticketNumber} · {ticket.serviceName} · {ticket.queueName} ·{' '}
                      {ticket.businessDate}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </label>
          ) : (
            <p className="text-sm text-muted-foreground">No tickets on this page.</p>
          )}
          <HistoryPagination
            offset={offset}
            hasMore={tickets.data.hasMore ?? false}
            onPage={setOffset}
            label="ticket"
          />
          {selectedTicket ? (
            <TicketHistory
              key={selectedTicket.id}
              scope="manager"
              ticketId={selectedTicket.id}
              userId={managerId}
            />
          ) : null}
        </>
      ) : null}
    </details>
  )
}
