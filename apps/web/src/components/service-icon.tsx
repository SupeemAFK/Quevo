import {
  CreditCard,
  HandCoins,
  Landmark,
  type LucideIcon,
  Settings2,
  Smartphone,
  Store,
} from 'lucide-react'

const serviceIcons: Array<[RegExp, LucideIcon]> = [
  [/account\s*(opening|open)|savings|deposit|everyday account/i, Landmark],
  [/card|credit|debit/i, CreditCard],
  [/loan|borrow|financ/i, HandCoins],
  [/digital|mobile|online|internet banking/i, Smartphone],
  [/maintenance|update|change|manage/i, Settings2],
]

export function serviceIconFor(name: string): LucideIcon {
  return serviceIcons.find(([pattern]) => pattern.test(name))?.[1] ?? Store
}

export function ServiceIcon({
  name,
  className,
  size = 18,
}: {
  name: string
  className?: string
  size?: number
}) {
  const Icon = serviceIconFor(name)
  return <Icon aria-hidden="true" className={className} size={size} />
}
