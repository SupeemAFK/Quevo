import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CustomerCallAlert } from './customer-call-alert'

const ticket = {
  id: 'call-test',
  status: 'WAITING',
  ticketNumber: '14',
  queueName: 'General service',
}

afterEach(() => {
  sessionStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  document.title = ''
})

describe('CustomerCallAlert', () => {
  it('asks only on click and provides a dismissible alert after denial', async () => {
    const user = userEvent.setup()
    const requestPermission = vi.fn().mockResolvedValue('denied')
    const notification = Object.assign(vi.fn(), { requestPermission, permission: 'denied' })
    const sound = vi.fn()
    vi.stubGlobal('Notification', notification)
    vi.stubGlobal('AudioContext', sound)

    const page = render(<CustomerCallAlert ticket={ticket} />)
    expect(requestPermission).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Enable browser notifications' }))
    expect(requestPermission).toHaveBeenCalledTimes(1)
    expect(await screen.findByRole('status')).toHaveTextContent('Call alerts will still appear')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    const called = { ...ticket, status: 'PENDING' }
    page.rerender(<CustomerCallAlert ticket={called} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('Ticket 14 called')
    expect(screen.getByRole('alert')).toHaveTextContent(ticket.queueName)
    expect(screen.getByRole('link', { name: 'View ticket' })).toHaveAttribute(
      'href',
      '#ticket-number-heading',
    )
    expect(notification).not.toHaveBeenCalled()
    expect(sound).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: 'Dismiss call alert' }))
    page.rerender(<CustomerCallAlert ticket={{ ...called }} />)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    page.unmount()
    render(<CustomerCallAlert ticket={called} />)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('updates the hidden tab after a detected call and restores its title', async () => {
    document.title = 'Your ticket'
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    const close = vi.fn()
    const notification = Object.assign(
      vi.fn(function desktopNotification() {
        return { close }
      }),
      {
        permission: 'granted',
      },
    )
    vi.stubGlobal('Notification', notification)

    const { rerender } = render(<CustomerCallAlert ticket={{ ...ticket, status: 'PENDING' }} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('Ticket 14 called')
    expect(document.title).toBe('Ticket 14 called | Your ticket')
    expect(notification).toHaveBeenCalledExactlyOnceWith('Ticket 14 called', {
      body: ticket.queueName,
      tag: ticket.id,
    })
    hidden.mockReturnValue(false)
    fireEvent(document, new Event('visibilitychange'))
    expect(document.title).toBe('Your ticket')
    rerender(<CustomerCallAlert ticket={{ ...ticket, status: 'OPERATING' }} />)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(close).toHaveBeenCalledTimes(1)
  })
})
