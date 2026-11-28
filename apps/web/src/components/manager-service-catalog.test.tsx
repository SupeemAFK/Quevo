import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ManagedService } from '@/lib/manager'
import { ManagerServiceCatalog } from './manager-service-catalog'

const services: ManagedService[] = [
  { id: 'service-1', name: 'Account Opening', active: true },
  { id: 'service-2', name: 'Passport Renewal', active: false },
]

function renderCatalog(overrides: Partial<Parameters<typeof ManagerServiceCatalog>[0]> = {}) {
  const onCreate = vi.fn()
  const onUpdate = vi.fn()
  render(
    <ManagerServiceCatalog
      branchName="Demo Branch"
      busy={false}
      error=""
      notice=""
      onCreate={onCreate}
      onUpdate={onUpdate}
      services={services}
      {...overrides}
    />,
  )
  return { onCreate, onUpdate }
}

describe('ManagerServiceCatalog', () => {
  it('lists active and paused services with their current state', () => {
    renderCatalog()

    expect(screen.getByLabelText('Service name for Account Opening')).toHaveValue('Account Opening')
    expect(screen.getByText('Active')).toBeInTheDocument()
    expect(screen.getByText('Paused')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pause service' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Activate service' })).toBeInTheDocument()
  })

  it('adds a service with a trimmed name', async () => {
    const user = userEvent.setup()
    const { onCreate } = renderCatalog()

    await user.type(screen.getByLabelText('New service name'), '  Savings Account  ')
    await user.click(screen.getByRole('button', { name: 'Add service' }))

    expect(onCreate).toHaveBeenCalledWith('Savings Account')
    expect(screen.getByLabelText('New service name')).toHaveValue('')
  })

  it('keeps the add button disabled until a name is entered', async () => {
    const user = userEvent.setup()
    const { onCreate } = renderCatalog()

    expect(screen.getByRole('button', { name: 'Add service' })).toBeDisabled()
    await user.type(screen.getByLabelText('New service name'), '   ')
    expect(screen.getByRole('button', { name: 'Add service' })).toBeDisabled()
    expect(onCreate).not.toHaveBeenCalled()
  })

  it('saves a renamed service and toggles its active state', async () => {
    const user = userEvent.setup()
    const { onUpdate } = renderCatalog()

    const nameInput = screen.getByLabelText('Service name for Account Opening')
    await user.clear(nameInput)
    await user.type(nameInput, '  New Accounts  ')
    await user.click(screen.getAllByRole('button', { name: 'Save name' })[0])
    expect(onUpdate).toHaveBeenCalledWith(services[0], 'New Accounts', true)

    await user.click(screen.getByRole('button', { name: 'Pause service' }))
    expect(onUpdate).toHaveBeenCalledWith(services[0], 'New Accounts', false)

    await user.click(screen.getByRole('button', { name: 'Activate service' }))
    expect(onUpdate).toHaveBeenCalledWith(services[1], 'Passport Renewal', true)
  })

  it('shows feedback and an empty state', () => {
    renderCatalog({ error: 'Could not save.', notice: 'Saved.', services: [] })

    expect(screen.getByRole('alert')).toHaveTextContent('Could not save.')
    expect(screen.getByText('Saved.')).toBeInTheDocument()
    expect(
      screen.getByText('No services yet. Add the services customers should be able to join.'),
    ).toBeInTheDocument()
  })
})
