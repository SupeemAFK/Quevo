import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ManagedService, ManagerCounter, ManagerOperator, ManagerQueue } from '@/lib/manager'
import { ManagerQueuesCounters } from './manager-queues-counters'

const services: ManagedService[] = [{ id: 'service-1', name: 'General Service', active: true }]
const queues: ManagerQueue[] = [
  { id: 'service-1', serviceId: 'service-1', name: 'Main queue', active: true, operatorIds: [] },
  { id: 'queue-2', serviceId: 'service-1', name: 'Priority', active: true, operatorIds: ['op-1'] },
]
const counters: ManagerCounter[] = [
  { id: 'counter-1', name: 'Counter 1', active: true, queueIds: ['service-1'], operatorIds: [] },
]
const operators: ManagerOperator[] = [{ id: 'op-1', displayName: 'Alex Operator' }]

function renderSection(overrides: Partial<Parameters<typeof ManagerQueuesCounters>[0]> = {}) {
  const handlers = {
    onCreateQueue: vi.fn(),
    onUpdateQueue: vi.fn(),
    onSetJoinControl: vi.fn(),
    onSetQueueOperators: vi.fn(),
    onCreateCounter: vi.fn(),
    onUpdateCounter: vi.fn(),
    onSetCounterAssignments: vi.fn(),
  }
  render(
    <ManagerQueuesCounters
      branchName="Demo Branch"
      branchTimezone="UTC"
      busy={false}
      counters={counters}
      error=""
      notice=""
      operators={operators}
      queues={queues}
      services={services}
      {...handlers}
      {...overrides}
    />,
  )
  return handlers
}

describe('ManagerQueuesCounters', () => {
  it('renames and disables queues, and assigns operators per queue', async () => {
    const user = userEvent.setup()
    const { onUpdateQueue, onSetQueueOperators } = renderSection()

    expect(screen.getByDisplayValue('Main queue')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Queues for General Service' })).toBeInTheDocument()

    const priorityName = screen.getByLabelText('Queue name for Priority')
    await user.clear(priorityName)
    await user.type(priorityName, 'Express')
    await user.click(screen.getAllByRole('button', { name: 'Rename' })[1])
    expect(onUpdateQueue).toHaveBeenCalledWith(queues[1], 'Express', true)

    await user.click(screen.getAllByRole('button', { name: 'Disable queue' })[1])
    expect(onUpdateQueue).toHaveBeenCalledWith(queues[1], 'Priority', false)

    // Priority already has op-1 assigned.
    await user.click(screen.getByRole('button', { name: 'Operators (1)' }))
    const checkbox = screen.getByRole('checkbox', { name: 'Alex Operator' })
    expect(checkbox).toBeChecked()
    await user.click(checkbox)
    await user.click(screen.getByRole('button', { name: 'Save operators' }))
    expect(onSetQueueOperators).toHaveBeenCalledWith(queues[1], [])
  })

  it('adds a queue under a service', async () => {
    const user = userEvent.setup()
    const { onCreateQueue } = renderSection()

    await user.type(screen.getByLabelText('New queue name for General Service'), 'New line')
    await user.click(screen.getByRole('button', { name: 'Add queue' }))
    expect(onCreateQueue).toHaveBeenCalledWith('service-1', 'New line')
  })

  it('manages counters with queue and operator assignments', async () => {
    const user = userEvent.setup()
    const { onCreateCounter, onUpdateCounter, onSetCounterAssignments } = renderSection()

    await user.type(screen.getByLabelText('New counter name'), 'Counter 2')
    await user.click(screen.getByRole('button', { name: 'Add counter' }))
    expect(onCreateCounter).toHaveBeenCalledWith('Counter 2')

    await user.click(screen.getByRole('button', { name: 'Pause counter' }))
    expect(onUpdateCounter).toHaveBeenCalledWith(counters[0], 'Counter 1', false)

    await user.click(screen.getByRole('button', { name: 'Assignments' }))
    const queuesGroup = screen.getByRole('group', { name: 'Assignments for Counter 1' })
    expect(queuesGroup).toBeInTheDocument()
    await user.click(screen.getByRole('checkbox', { name: 'Priority' }))
    await user.click(screen.getByRole('checkbox', { name: 'Alex Operator' }))
    await user.click(screen.getByRole('button', { name: 'Save assignments' }))
    expect(onSetCounterAssignments).toHaveBeenCalledWith(
      counters[0],
      ['service-1', 'queue-2'],
      ['op-1'],
    )
  })
})
