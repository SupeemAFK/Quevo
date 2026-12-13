import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { components } from '@/client/api/schema'
import { CustomerServiceSelection } from './customer-service-selection'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    params,
    children,
    ...props
  }: {
    to: string
    params?: Record<string, string>
    children: ReactNode
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={to.replace('$ticketId', params?.ticketId ?? '')} {...props}>
      {children}
    </a>
  ),
}))

type Service = components['schemas']['queue.ServiceResponse']
type ActiveTicket = components['schemas']['queue.TicketResponse']

const generalService: Service = {
  id: 'service-1',
  branchId: 'branch-1',
  branchName: 'Demo Branch',
  name: 'General Service',
  queues: [{ id: 'q1', name: 'Main queue' }],
}

const passportService: Service = {
  id: 'service-2',
  branchId: 'branch-2',
  branchName: 'City Branch',
  name: 'Passport Service',
  queues: [{ id: 'q2', name: 'Main queue' }],
}

const multiQueueService: Service = {
  ...generalService,
  queues: [
    { id: 'q1', name: 'Main queue' },
    { id: 'q3', name: 'Priority queue' },
  ],
}

const serviceWithRequestForm: Service = {
  ...generalService,
  requestFields: [
    {
      id: 'account-type',
      label: 'Account type',
      required: true,
      type: 'single_select',
      options: ['Everyday account', 'Savings account'],
    },
  ],
}

const serviceWithOptionalRequestForm: Service = {
  ...generalService,
  requestFields: [
    {
      id: 'account-type-optional',
      label: 'Account type',
      required: false,
      type: 'single_select',
      options: ['Everyday account', 'Savings account'],
    },
  ],
}

const serviceWithReservedLookingAnswers: Service = {
  ...generalService,
  requestFields: [
    {
      id: 'notes',
      label: 'Additional details',
      required: false,
      type: 'short_text',
    },
    {
      id: 'account-type',
      label: 'Account type',
      required: true,
      type: 'single_select',
      options: ['Everyday account', '__quevo_no_answer__'],
    },
  ],
}

const queuelessService: Service = {
  ...generalService,
  queues: [],
}

const activeTicket: ActiveTicket = {
  id: 'ticket-1',
  branchId: 'branch-1',
  branchName: 'Demo Branch',
  businessDate: '2026-11-23',
  joinedAt: '2026-11-23T10:00:00Z',
  serviceId: 'service-1',
  queueId: 'q1',
  queueName: 'Main queue',
  serviceName: 'General Service',
  status: 'WAITING',
  ticketNumber: '12',
}

const previousDayTicket: ActiveTicket = {
  ...activeTicket,
  businessDate: '2026-11-22',
  joinedAt: '2026-11-22T10:00:00Z',
}

describe('CustomerServiceSelection', () => {
  it('preselects the only service and lets the customer join without an extra selection', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[generalService]}
      />,
    )

    expect(screen.getByText('General Service')).toBeInTheDocument()
    expect(screen.getByText('Demo Branch')).toBeInTheDocument()
    expect(screen.queryByRole('radio')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeEnabled()
    await user.tab()
    expect(screen.getByRole('button', { name: 'Join queue' })).toHaveFocus()
    await user.keyboard('{Enter}')

    expect(onJoin).toHaveBeenCalledWith({ service: generalService, queueId: 'q1' })
  })

  it('offers multiple services as keyboard-operable radio choices', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[generalService, passportService]}
      />,
    )

    const general = screen.getByRole('radio', { name: /General Service.*Demo Branch/ })
    const passport = screen.getByRole('radio', { name: /Passport Service.*City Branch/ })
    expect(general).not.toBeChecked()
    expect(passport).not.toBeChecked()
    await user.click(passport)
    expect(passport).toBeChecked()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeEnabled()
    await user.click(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledWith({ service: passportService, queueId: 'q2' })
  })

  it('sends the selected queue with the join request', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[multiQueueService]}
      />,
    )

    expect(screen.getByRole('radio', { name: /Main queue/ })).toBeChecked()
    await user.click(screen.getByRole('radio', { name: 'Priority queue' }))
    await user.click(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledWith({ service: multiQueueService, queueId: 'q3' })
  })

  it('uses the selected request-form option when joining a service', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[serviceWithRequestForm]}
      />,
    )

    const field = screen.getByRole('combobox', { name: 'Account type (required)' })
    await user.click(screen.getByRole('button', { name: 'Join queue' }))
    expect(screen.getByText('Answer this question to continue.')).toBeInTheDocument()
    expect(field).toHaveFocus()

    await user.click(field)
    await user.keyboard('{ArrowDown}')
    await user.click(await screen.findByRole('option', { name: 'Savings account' }))
    await user.click(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledWith({
      service: serviceWithRequestForm,
      queueId: 'q1',
      requestAnswers: { 'account-type': 'Savings account' },
    })
  })

  it('lets a customer clear an optional dropdown answer before joining', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[serviceWithOptionalRequestForm]}
      />,
    )

    const field = screen.getByRole('combobox', { name: 'Account type (optional)' })
    await user.click(field)
    await user.click(await screen.findByRole('option', { name: 'Savings account' }))
    await user.click(field)
    await user.click(await screen.findByRole('option', { name: 'No answer' }))
    await user.click(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledWith({
      service: serviceWithOptionalRequestForm,
      queueId: 'q1',
    })
  })

  it('preserves real answers that match the internal clear marker text', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[serviceWithReservedLookingAnswers]}
      />,
    )

    await user.type(
      screen.getByRole('textbox', { name: 'Additional details (optional)' }),
      '__quevo_no_answer__',
    )
    await user.click(screen.getByRole('combobox', { name: 'Account type (required)' }))
    await user.click(await screen.findByRole('option', { name: '__quevo_no_answer__' }))
    await user.click(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledWith({
      service: serviceWithReservedLookingAnswers,
      queueId: 'q1',
      requestAnswers: {
        notes: '__quevo_no_answer__',
        'account-type': '__quevo_no_answer__',
      },
    })
  })

  it('explains that a service must be chosen before the join action is available', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={vi.fn()}
        services={[generalService, passportService]}
      />,
    )

    expect(screen.getByText('Choose an available service to continue.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
  })

  it('shows a useful empty state when no active service is available', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={vi.fn()}
        services={[]}
      />,
    )

    expect(
      screen.getByText('No active services are available right now. Check again later.'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
  })

  it('does not allow joining a service without an active queue', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={vi.fn()}
        services={[queuelessService]}
      />,
    )

    expect(screen.getByText('This service has no active queues right now.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
  })

  it('keeps active tickets linked and prevents another join until they are terminal', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[activeTicket]}
        error=""
        joining={false}
        onJoin={vi.fn()}
        services={[generalService, passportService]}
      />,
    )

    expect(screen.getByRole('heading', { name: 'Your active tickets' })).toBeInTheDocument()
    expect(screen.getByText('12', { exact: true })).toBeInTheDocument()
    expect(screen.getByText('Waiting', { exact: true })).toBeInTheDocument()
    expect(
      screen.getByRole('link', {
        name: 'View ticket 12 (General Service at Demo Branch). Status: Waiting',
      }),
    ).toHaveAttribute('href', '/tickets/ticket-1')
    expect(screen.getByRole('status')).toHaveTextContent(
      'Your active ticket must be completed, skipped, cancelled, or marked as a no-show before you can join another service.',
    )
    expect(screen.getByRole('radio', { name: /General Service.*Demo Branch/ })).toBeDisabled()
    expect(screen.getByRole('radio', { name: /Passport Service.*City Branch/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
  })

  it('keeps the existing ticket available and disables another join', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[activeTicket]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[generalService, passportService]}
      />,
    )

    expect(screen.getByRole('link', { name: /View ticket 12/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Join queue' }))
    expect(onJoin).not.toHaveBeenCalled()
  })

  it('counts an active ticket from a prior business date toward the customer limit', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[previousDayTicket]}
        error=""
        joining={false}
        onJoin={vi.fn()}
        services={[generalService]}
      />,
    )

    expect(screen.getByRole('link', { name: /View ticket 12/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Join queue' })).toBeDisabled()
  })

  it('guards against rapid duplicate join events before the pending state rerenders', async () => {
    const user = userEvent.setup()
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining={false}
        onJoin={onJoin}
        services={[generalService]}
      />,
    )

    await user.dblClick(screen.getByRole('button', { name: 'Join queue' }))

    expect(onJoin).toHaveBeenCalledOnce()
  })

  it('shows an API duplicate-join error while retaining the active ticket link', () => {
    render(
      <CustomerServiceSelection
        activeTickets={[activeTicket]}
        error="You already have an active ticket. Wait until it is completed, skipped, cancelled, or marked as a no-show before joining another service."
        joining={false}
        onJoin={vi.fn()}
        services={[generalService]}
      />,
    )

    expect(screen.getByRole('alert')).toHaveTextContent(
      'You already have an active ticket. Wait until it is completed, skipped, cancelled, or marked as a no-show before joining another service.',
    )
    expect(screen.getByRole('link', { name: /View ticket 12/ })).toBeInTheDocument()
  })

  it('communicates pending work and disables controls against a second submission', () => {
    const onJoin = vi.fn()
    render(
      <CustomerServiceSelection
        activeTickets={[]}
        error=""
        joining
        onJoin={onJoin}
        services={[generalService]}
      />,
    )

    expect(screen.getByRole('status')).toHaveTextContent('Joining queue…')
    expect(screen.getByRole('button', { name: 'Joining queue…' })).toBeDisabled()
    expect(onJoin).not.toHaveBeenCalled()
  })
})
