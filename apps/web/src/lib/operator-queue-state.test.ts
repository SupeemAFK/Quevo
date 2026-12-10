import { describe, expect, it } from 'vitest'
import type { components } from '@/client/api/schema'
import { applyOperatorQueueMutation } from './operator-queue-state'

const activeTicket: components['schemas']['queue.OperatorTicketResponse'] = {
  id: 'ticket-1',
  ticketNumber: 'A101',
  status: 'PENDING',
  businessDate: '2026-11-30',
  joinedAt: '2026-11-30T10:00:00Z',
}

const current: components['schemas']['queue.OperatorQueueDetailResponse'] = {
  queue: {
    branchId: 'branch-1',
    branchName: 'Central',
    businessDate: '2026-11-30',
    queueId: 'queue-1',
    queueName: 'General',
    serviceId: 'service-1',
    serviceName: 'General Service',
  },
  current: activeTicket,
  waiting: [
    {
      id: 'ticket-2',
      ticketNumber: 'A102',
      status: 'WAITING',
      businessDate: '2026-11-30',
      joinedAt: '2026-11-30T10:01:00Z',
    },
  ],
}

const called = {
  id: 'ticket-2',
  ticketNumber: 'A102',
  status: 'PENDING',
  businessDate: '2026-11-30',
  joinedAt: '2026-11-30T10:01:00Z',
}

describe('applyOperatorQueueMutation', () => {
  it('moves the API-confirmed called ticket into current immediately', () => {
    const updated = applyOperatorQueueMutation(current, called, 'call-next')

    expect(updated?.current).toEqual(called)
    expect(updated?.waiting).toEqual([])
  })

  it('updates the current ticket from the successful start response', () => {
    const operating = { ...activeTicket, status: 'OPERATING' }

    expect(applyOperatorQueueMutation(current, operating, 'start')?.current).toEqual(operating)
  })

  it.each([
    ['complete', 'COMPLETED'],
    ['skip', 'SKIPPED'],
    ['no-show', 'NO_SHOW'],
  ] as const)('removes current from the local active view after %s succeeds', (action, status) => {
    expect(applyOperatorQueueMutation(current, { ...activeTicket, status }, action)).toMatchObject({
      current: undefined,
      waiting: current.waiting,
    })
  })

  it('keeps the cache untouched when the API reports no called ticket', () => {
    expect(applyOperatorQueueMutation(current, null, 'call-next')).toBe(current)
  })
})
