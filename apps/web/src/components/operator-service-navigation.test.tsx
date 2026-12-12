import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { components } from '@/client/api/schema'
import { OperatorServiceNavigation } from './operator-service-navigation'

type QueueOption = components['schemas']['queue.OperatorQueueResponse']

const generalQueue: QueueOption = {
  branchId: 'branch-1',
  branchName: 'Demo Branch',
  serviceId: 'service-1',
  serviceName: 'General Service',
  queueId: 'queue-1',
  queueName: 'Main queue',
  businessDate: '2026-11-22',
  waitingCount: 1,
}

const passportQueue: QueueOption = {
  branchId: 'branch-2',
  branchName: 'City Branch',
  serviceId: 'service-2',
  serviceName: 'Passport Service',
  queueId: 'queue-2',
  queueName: 'Main queue',
  businessDate: '2026-11-22',
  waitingCount: 0,
  hasCurrentTicket: true,
}

describe('OperatorServiceNavigation', () => {
  it('provides a compact mobile selector and desktop service navigation', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    render(
      <OperatorServiceNavigation
        onSelect={onSelect}
        queues={[generalQueue, passportQueue]}
        selectedQueueKey="branch-1:queue-1"
      />,
    )

    const navigation = screen.getByRole('navigation', { name: 'Assigned queues' })
    expect(navigation).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /General Service.*Demo Branch.*1 waiting/ }),
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      screen.getByRole('button', {
        name: /Passport Service.*City Branch.*0 waiting.*Current ticket/,
      }),
    ).toHaveAttribute('aria-pressed', 'false')

    const mobileSelector = screen.getByRole('combobox', { name: 'Service' })
    expect(mobileSelector).toHaveClass('min-h-11')
    await user.click(mobileSelector)
    await user.keyboard('{ArrowDown}')
    expect(
      await screen.findByRole('option', { name: /^1 waiting.*General Service/ }),
    ).toBeInTheDocument()
    await user.click(
      await screen.findByRole('option', { name: /^Current ticket · 0 waiting.*Passport Service/ }),
    )

    expect(onSelect).toHaveBeenCalledWith(passportQueue)
  })

  it('shows only existing work when the operator cannot call new tickets in a queue', async () => {
    const user = userEvent.setup()
    render(
      <OperatorServiceNavigation
        onSelect={vi.fn()}
        queues={[generalQueue, { ...passportQueue, assignedOnly: true, waitingCount: 5 }]}
        selectedQueueKey="branch-1:queue-1"
      />,
    )

    expect(
      screen.getByRole('button', { name: /Passport Service.*Current ticket only/ }),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('combobox', { name: 'Service' }))
    await user.keyboard('{ArrowDown}')
    expect(
      await screen.findByRole('option', { name: /^Current ticket only.*Passport Service/ }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/5 waiting/)).not.toBeInTheDocument()
  })

  it('omits service selection for a single assigned queue', () => {
    const { container } = render(
      <OperatorServiceNavigation
        onSelect={vi.fn()}
        queues={[generalQueue]}
        selectedQueueKey="branch-1:queue-1"
      />,
    )

    expect(container).toBeEmptyDOMElement()
  })
})
