import type { components } from '@/client/api/schema'

type QueueDetail = components['schemas']['queue.OperatorQueueDetailResponse']
type QueueTicket = components['schemas']['queue.OperatorTicketResponse']
type QueueAction = 'call-next' | 'start' | 'complete' | 'skip' | 'no-show'

const terminalActions = new Set<QueueAction>(['complete', 'skip', 'no-show'])

export function applyOperatorQueueMutation(
  current: QueueDetail | undefined,
  ticket: QueueTicket | null,
  action: QueueAction,
): QueueDetail | undefined {
  if (!current || !ticket) return current

  if (action === 'call-next') {
    return {
      ...current,
      current: ticket,
      waiting: current.waiting.filter((waitingTicket) => waitingTicket.id !== ticket.id),
    }
  }

  if (terminalActions.has(action)) return { ...current, current: undefined }
  return { ...current, current: ticket }
}
