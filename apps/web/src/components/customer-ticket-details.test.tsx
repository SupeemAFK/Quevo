import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { components } from '@/client/api/schema'
import { CustomerTicketDetails } from './customer-ticket-details'
import { ticketStatusLabel } from './ticket-status'

type Ticket = components['schemas']['queue.TicketResponse']

const ticket: Ticket = {
  id: 'ticket-1',
  branchId: 'branch-1',
  branchName: 'Demo Branch',
  businessDate: '2026-11-22',
  joinedAt: '2026-11-22T10:00:00Z',
  serviceId: 'service-1',
  queueId: 'q1',
  queueName: 'Main queue',
  serviceName: 'General Service',
  status: 'WAITING',
  ticketNumber: '12',
}

describe('CustomerTicketDetails', () => {
  it.each([
    [
      'WAITING',
      'Waiting',
      "You're in the queue. Keep this page open or check back for updates.",
      'text-muted-foreground',
    ],
    ['PENDING', 'Called', "It's your turn. Please go to the service desk now.", 'text-status-info'],
    [
      'OPERATING',
      'In service',
      'Your service is in progress. Stay with the operator.',
      'text-brand-green',
    ],
    ['COMPLETED', 'Completed', 'Your service is complete.', 'text-status-success'],
    [
      'SKIPPED',
      'Skipped',
      'This ticket was skipped. Please speak with the service desk for guidance.',
      'text-status-warning',
    ],
    [
      'CANCELLED',
      'Cancelled',
      'You cancelled this ticket. You can join the queue again if you still need service.',
      'text-status-danger',
    ],
  ])(
    'shows the %s status as %s with useful guidance and semantic color',
    (status, label, guidance, color) => {
      render(
        <CustomerTicketDetails
          feedback={null}
          onRefresh={vi.fn()}
          refreshing={false}
          ticket={{ ...ticket, status }}
        />,
      )

      expect(screen.getByTestId('ticket-number')).toHaveTextContent('12')
      const statusLabel = screen.getByText(label)
      expect(statusLabel).toBeInTheDocument()
      expect(statusLabel.closest('span.rounded-md')).toHaveClass(color)
      expect(screen.getByText(guidance)).toBeInTheDocument()
      expect(ticketStatusLabel(status)).toBe(label)
      expect(screen.getByText('General Service')).toBeInTheDocument()
      expect(screen.getByText('Demo Branch')).toBeInTheDocument()
      expect(screen.getByText('2026-11-22')).toBeInTheDocument()
    },
  )

  it('preserves rank after a business date changes and hides the upcoming service estimate', () => {
    const { rerender } = render(
      <CustomerTicketDetails
        feedback={null}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={{
          ...ticket,
          queueProgress: {
            currentBusinessDate: true,
            position: 1,
            estimateAvailable: true,
            estimatedWaitMinutes: 0,
          },
        }}
      />,
    )
    expect(screen.getByText('Next to be called')).toBeInTheDocument()
    expect(screen.getByText('About 0 min')).toBeInTheDocument()

    rerender(
      <CustomerTicketDetails
        feedback={null}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={{
          ...ticket,
          queueProgress: { currentBusinessDate: false, position: 1, estimateAvailable: false },
        }}
      />,
    )
    expect(
      screen.getByText(`Queue position on ${ticket.businessDate}`).nextElementSibling,
    ).toHaveTextContent('1')
    expect(screen.getByText('Unavailable')).toBeInTheDocument()
    expect(screen.getByText(/different business date/)).toBeInTheDocument()
    expect(screen.queryByText('Next to be called')).not.toBeInTheDocument()
    expect(screen.queryByText(/too few recent/)).not.toBeInTheDocument()
  })

  it('requests an explicit refresh and shows success feedback', async () => {
    const user = userEvent.setup()
    const onRefresh = vi.fn()
    const { rerender } = render(
      <CustomerTicketDetails
        feedback={null}
        onRefresh={onRefresh}
        refreshing={false}
        ticket={ticket}
      />,
    )

    await user.tab()
    expect(screen.getByRole('button', { name: 'Refresh status' })).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(onRefresh).toHaveBeenCalledOnce()
    rerender(
      <CustomerTicketDetails
        feedback={{ message: 'Ticket status updated.', kind: 'success' }}
        onRefresh={onRefresh}
        refreshing={false}
        ticket={ticket}
      />,
    )
    expect(screen.getByRole('status')).toHaveTextContent('Ticket status updated.')
  })

  it('keeps the ticket surface neutral so its status badge carries the state color', () => {
    render(
      <CustomerTicketDetails
        feedback={null}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    const ticketSection = screen.getByRole('region', { name: /your ticket number/i })
    expect(ticketSection).toHaveClass('border', 'queue-ticket')
    expect(ticketSection).not.toHaveClass('before:bg-brand-green')
  })

  it('keeps ticket details visible and announces loading during a refresh', () => {
    render(<CustomerTicketDetails feedback={null} onRefresh={vi.fn()} refreshing ticket={ticket} />)

    expect(screen.getByTestId('ticket-number')).toHaveTextContent('12')
    expect(screen.getByRole('button', { name: 'Refreshing…' })).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('Refreshing ticket status…')
  })

  it('confirms before cancelling a waiting ticket', async () => {
    const user = userEvent.setup()
    const onCancel = vi.fn()
    render(
      <CustomerTicketDetails
        feedback={null}
        onCancel={onCancel}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Leave queue' }))
    const dialog = screen.getByRole('dialog', { name: 'Leave this queue?' })
    expect(within(dialog).getByText(/Ticket 12 will be cancelled/)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Cancel ticket' }))
    expect(onCancel).toHaveBeenCalledOnce()
  })

  it('keeps the ticket when the customer dismisses the confirmation', async () => {
    const user = userEvent.setup()
    const onCancel = vi.fn()
    render(
      <CustomerTicketDetails
        feedback={null}
        onCancel={onCancel}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Leave queue' }))
    await user.click(screen.getByRole('button', { name: 'Keep waiting' }))
    expect(onCancel).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('only offers cancellation while the ticket is waiting', () => {
    const { rerender } = render(
      <CustomerTicketDetails
        feedback={null}
        onCancel={vi.fn()}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )
    expect(screen.getByRole('button', { name: 'Leave queue' })).toBeInTheDocument()

    rerender(
      <CustomerTicketDetails
        feedback={null}
        onCancel={vi.fn()}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={{ ...ticket, status: 'PENDING' }}
      />,
    )
    expect(screen.queryByRole('button', { name: 'Leave queue' })).not.toBeInTheDocument()
  })

  it('shows cancellation progress and errors inside the confirmation', async () => {
    const user = userEvent.setup()
    const { rerender } = render(
      <CustomerTicketDetails
        feedback={null}
        onCancel={vi.fn()}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Leave queue' }))
    rerender(
      <CustomerTicketDetails
        cancelError="This ticket can no longer be cancelled."
        cancelling
        feedback={null}
        onCancel={vi.fn()}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    expect(screen.getByRole('button', { name: 'Cancelling…' })).toBeDisabled()
    expect(screen.getByRole('alert')).toHaveTextContent('This ticket can no longer be cancelled.')
  })

  it('keeps ticket details visible after a refresh failure', () => {
    render(
      <CustomerTicketDetails
        feedback={{
          message: 'Could not refresh ticket status. Please try again.',
          kind: 'error',
        }}
        onRefresh={vi.fn()}
        refreshing={false}
        ticket={ticket}
      />,
    )

    expect(screen.getByTestId('ticket-number')).toHaveTextContent('12')
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not refresh ticket status. Please try again.',
    )
  })
})
