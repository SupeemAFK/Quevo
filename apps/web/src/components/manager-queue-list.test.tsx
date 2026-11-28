import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ManagerQueueList } from './manager-queue-list'

const queues = [
  { id: 'queue-main', name: 'Main queue', active: true },
  { id: 'queue-appointments', name: 'Appointments', active: false },
]

describe('ManagerQueueList', () => {
  it('adds a queue with a trimmed name', async () => {
    const user = userEvent.setup()
    const onCreate = vi.fn()
    render(
      <ManagerQueueList
        busy={false}
        onCreate={onCreate}
        onRename={vi.fn()}
        onToggle={vi.fn()}
        queues={[]}
        serviceName="General Service"
      />,
    )

    expect(screen.getByText(/No queues yet/)).toBeInTheDocument()

    await user.type(screen.getByLabelText('New queue for General Service'), '  Priority queue  ')
    await user.click(screen.getByRole('button', { name: /Add queue/ }))

    expect(onCreate).toHaveBeenCalledWith('Priority queue')
  })

  it('renames and toggles an existing queue', async () => {
    const user = userEvent.setup()
    const onRename = vi.fn()
    const onToggle = vi.fn()
    render(
      <ManagerQueueList
        busy={false}
        onCreate={vi.fn()}
        onRename={onRename}
        onToggle={onToggle}
        queues={queues}
        serviceName="General Service"
      />,
    )

    expect(screen.getByText('Paused')).toBeInTheDocument()

    const [mainName] = screen.getAllByLabelText('Queue name')
    await user.clear(mainName)
    await user.type(mainName, 'Priority queue')
    await user.click(screen.getAllByRole('button', { name: /Save name/ })[0])
    expect(onRename).toHaveBeenCalledWith('queue-main', 'Priority queue')

    await user.click(screen.getAllByRole('button', { name: 'Pause' })[0])
    expect(onToggle).toHaveBeenCalledWith(queues[0], 'Priority queue')
  })

  it('disables actions for a whitespace-only queue name', async () => {
    const user = userEvent.setup()
    render(
      <ManagerQueueList
        busy={false}
        onCreate={vi.fn()}
        onRename={vi.fn()}
        onToggle={vi.fn()}
        queues={queues}
        serviceName="General Service"
      />,
    )

    const [mainName] = screen.getAllByLabelText('Queue name')
    await user.clear(mainName)
    await user.type(mainName, '   ')

    expect(screen.getAllByRole('button', { name: /Save name/ })[0]).toBeDisabled()
    expect(screen.getAllByRole('button', { name: 'Pause' })[0]).toBeDisabled()
  })
})
