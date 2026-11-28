import type { Identity } from './auth'

type AppRole = Identity['role']

type AppEntry = {
  path: '/customer' | '/operator' | '/manager'
  navLabel: string
  landingLabel: string
  footerLabel: string
  roleLabel: string
}

export function appEntry(role: AppRole): AppEntry {
  if (role === 'BRANCH_MANAGER') {
    return {
      path: '/manager',
      navLabel: 'Branch setup',
      landingLabel: 'Open branch setup',
      footerLabel: 'Branch setup',
      roleLabel: 'Branch manager',
    }
  }
  if (role === 'OPERATOR') {
    return {
      path: '/operator',
      navLabel: 'Operator queue',
      landingLabel: 'Open operator queue',
      footerLabel: 'Open queue',
      roleLabel: 'Operator',
    }
  }
  return {
    path: '/customer',
    navLabel: 'Choose a service',
    landingLabel: 'Open customer queue',
    footerLabel: 'Open queue',
    roleLabel: 'Customer',
  }
}
