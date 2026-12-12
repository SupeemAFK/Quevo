import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getServiceSummary, type ManagedService } from '@/lib/manager'

export function ManagerServiceSummary({
  managerId,
  branchId,
  services,
}: {
  managerId: string
  branchId: string
  services: ManagedService[]
}) {
  const [selectedId, setSelectedId] = useState('')
  const serviceId = services.find((service) => service.id === selectedId)?.id ?? services[0]?.id
  const [from, setFrom] = useState(() =>
    new Date(Date.now() - 6 * 86400000).toISOString().slice(0, 10),
  )
  const [to, setTo] = useState(() => new Date().toISOString().slice(0, 10))
  const invalidDates = !from || !to || from > to
  const summary = useQuery({
    queryKey: ['manager', managerId, branchId, 'summary', serviceId, from, to],
    queryFn: () => getServiceSummary({ data: { branchId, serviceId: serviceId ?? '', from, to } }),
    enabled: !!serviceId && !invalidDates,
    retry: false,
  })
  const data = summary.data

  return (
    <section aria-labelledby="manager-summary-heading" className="space-y-4 border-t pt-6">
      <h2 className="text-xl font-semibold" id="manager-summary-heading">
        Service summary
      </h2>
      {serviceId ? (
        <>
          <div className="flex flex-wrap gap-3">
            <label className="grid gap-1.5 text-sm font-medium" htmlFor="manager-summary-service">
              Summary service
              <Select onValueChange={setSelectedId} value={serviceId}>
                <SelectTrigger id="manager-summary-service">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {services.map((service) => (
                    <SelectItem key={service.id} value={service.id}>
                      {service.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">
              Start date (UTC)
              <input
                className="min-h-11 rounded-md border border-input bg-card px-3"
                type="date"
                onChange={(event) => setFrom(event.target.value)}
                value={from}
              />
            </label>
            <label className="grid gap-1.5 text-sm font-medium">
              End date (UTC)
              <input
                className="min-h-11 rounded-md border border-input bg-card px-3"
                type="date"
                onChange={(event) => setTo(event.target.value)}
                value={to}
              />
            </label>
          </div>
          {invalidDates ? (
            <FeedbackMessage kind="error">
              Enter a start date on or before the end date.
            </FeedbackMessage>
          ) : null}
          {!invalidDates && summary.isPending ? (
            <LoadingMessage>Loading service summary…</LoadingMessage>
          ) : null}
          {summary.isError ? (
            <div className="space-y-2">
              <FeedbackMessage kind="error">{summary.error.message}</FeedbackMessage>
              <Button
                variant="outline"
                onClick={() => void summary.refetch()}
                disabled={summary.isFetching}
              >
                Retry summary
              </Button>
            </div>
          ) : null}
          {data ? (
            <>
              {!data.completed &&
              !data.skipped &&
              !data.cancelled &&
              !data.noShow &&
              data.averageWaitSeconds == null &&
              data.averageServiceSeconds == null ? (
                <p className="text-sm text-muted-foreground">No queue activity for this range.</p>
              ) : null}
              <dl className="grid grid-cols-2 gap-4 border-y py-4 sm:grid-cols-3">
                {[
                  ['Completed', data.completed],
                  ['Skipped', data.skipped],
                  ['Cancelled', data.cancelled],
                  ['No-show', data.noShow],
                  ['Average wait', formatSeconds(data.averageWaitSeconds)],
                  ['Average service', formatSeconds(data.averageServiceSeconds)],
                ].map(([label, value]) => (
                  <div key={label}>
                    <dt className="text-sm text-muted-foreground">{label}</dt>
                    <dd className="text-xl font-semibold tabular-nums">{value}</dd>
                  </div>
                ))}
              </dl>
              <p className="text-sm text-muted-foreground">
                Counts use the date each ticket reached its final state. Wait runs from join to call
                and uses the call date. Service runs from start to completion and uses the
                completion date.
              </p>
            </>
          ) : null}
        </>
      ) : (
        <p className="text-sm text-muted-foreground">Add a service to view its summary.</p>
      )}
    </section>
  )
}

function formatSeconds(seconds: number | null | undefined) {
  if (seconds == null) return 'No data'
  const total = Math.round(seconds)
  return `${Math.floor(total / 60)}m ${total % 60}s`
}
