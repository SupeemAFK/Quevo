import { useMutation, useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import type { components } from '@/client/api/schema'
import { automaticRefreshOptions } from '@/lib/automatic-refresh'
import { getBranchOperations, setQueueWaitThreshold } from '@/lib/manager'
import { usePageActivity } from '@/lib/use-page-activity'
import { FeedbackMessage, LoadingMessage } from './feedback-message'
import { Button } from './ui/button'

type QueueOperations = components['schemas']['queue.QueueOperations']

export function ManagerOperations({
  branchId,
  managerId,
}: {
  branchId: string
  managerId: string
}) {
  const pageActive = usePageActivity()
  const operations = useQuery({
    queryKey: ['manager', managerId, branchId, 'operations'],
    queryFn: () => getBranchOperations({ data: branchId }),
    retry: false,
    ...automaticRefreshOptions(pageActive),
  })
  const data = operations.data

  function refresh() {
    return operations.refetch()
  }

  return (
    <section aria-labelledby="operations-heading" className="space-y-4 border-t pt-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 id="operations-heading" className="text-xl font-semibold">
            Live operations
          </h2>
          {data ? (
            <p className="mt-1 text-sm text-muted-foreground">
              Business date {data.businessDate} ({data.timezone})
            </p>
          ) : null}
        </div>
        <Button variant="outline" onClick={() => void refresh()} disabled={operations.isFetching}>
          <RefreshCw aria-hidden="true" />
          Refresh operations
        </Button>
      </div>
      {operations.isPending ? <LoadingMessage>Loading branch operations…</LoadingMessage> : null}
      {operations.isError ? (
        <FeedbackMessage kind="error">
          {data
            ? 'Could not refresh. Showing the last loaded queue activity.'
            : operations.error.message}
        </FeedbackMessage>
      ) : null}
      {data ? (
        <>
          <dl className="grid grid-cols-2 gap-4 border-y py-4 sm:grid-cols-3">
            <div>
              <dt className="text-sm text-muted-foreground">Enabled counters</dt>
              <dd className="text-xl font-semibold tabular-nums">{data.enabledCounters}</dd>
            </div>
            <div>
              <dt className="text-sm text-muted-foreground">Assigned operators</dt>
              <dd className="text-xl font-semibold tabular-nums">{data.assignedOperators}</dd>
            </div>
            <div aria-live="polite">
              <dt className="text-sm text-muted-foreground">Wait alerts</dt>
              <dd className="text-xl font-semibold tabular-nums">{data.alertCount}</dd>
            </div>
          </dl>
          {data.queues.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              There are no queues configured for this branch.
            </p>
          ) : (
            <ul className="divide-y">
              {data.queues.map((queue) => (
                <li className="py-4" key={queue.id}>
                  <OperationsQueue branchId={branchId} queue={queue} refresh={refresh} />
                </li>
              ))}
            </ul>
          )}
        </>
      ) : null}
    </section>
  )
}

function OperationsQueue({
  branchId,
  queue,
  refresh,
}: {
  branchId: string
  queue: QueueOperations
  refresh: () => Promise<unknown>
}) {
  const name = `${queue.serviceName} · ${queue.name}`
  const [draft, setDraft] = useState<string | null>(null)
  const limit = draft ?? String(queue.waitThresholdMinutes)
  const threshold = useMutation({
    mutationFn: (minutes: number) =>
      setQueueWaitThreshold({ data: { branchId, queueId: queue.id, minutes } }),
    onSuccess: async () => {
      await refresh()
      setDraft(null)
    },
  })

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!threshold.isPending) threshold.mutate(Number(limit))
  }

  return (
    <article aria-label={name} className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <h3 className="break-words font-medium">{name}</h3>
        {!queue.active || queue.paused ? (
          <span className="text-sm text-muted-foreground">
            {queue.active ? 'New joins paused' : 'Disabled'}
          </span>
        ) : null}
        {queue.waitAlert ? (
          <span className="rounded-md border border-destructive px-2 py-1 text-sm font-semibold text-destructive">
            Wait over {queue.waitThresholdMinutes} min
          </span>
        ) : null}
      </div>
      <dl className="grid grid-cols-2 gap-3 rounded-md border bg-card p-3 text-sm sm:grid-cols-4 lg:grid-cols-7">
        {[
          ['Waiting', queue.waiting],
          [
            'Longest wait',
            queue.waiting
              ? `${Math.floor(queue.longestWaitSeconds / 60)}m ${queue.longestWaitSeconds % 60}s`
              : '—',
          ],
          ['Called', queue.called],
          ['In service', queue.inService],
          ['Completed', queue.completed],
          ['Cancelled', queue.cancelled],
          ['No-show', queue.noShow],
        ].map(([label, value]) => (
          <div key={label}>
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <form className="flex flex-wrap items-end gap-2" onSubmit={save}>
        <label className="grid gap-1 text-sm font-medium">
          Wait alert threshold (minutes)
          <input
            className="min-h-11 w-32 rounded-md border border-input bg-card px-3"
            type="number"
            required
            min={1}
            max={1440}
            value={limit}
            onChange={(event) => {
              setDraft(event.target.value)
              threshold.reset()
            }}
          />
        </label>
        <Button
          type="submit"
          variant="outline"
          disabled={threshold.isPending || Number(limit) === queue.waitThresholdMinutes}
        >
          Save threshold
        </Button>
      </form>
      {threshold.isError ? (
        <FeedbackMessage kind="error">{threshold.error.message}</FeedbackMessage>
      ) : null}
      {threshold.isSuccess ? (
        <FeedbackMessage kind="success">Wait threshold saved.</FeedbackMessage>
      ) : null}
    </article>
  )
}
