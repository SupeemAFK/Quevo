import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { getServiceFeedback, type ManagedService } from '@/lib/manager'
import { FeedbackMessage, LoadingMessage } from './feedback-message'
import { Button } from './ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select'

export function ManagerServiceFeedback({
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
  const feedback = useQuery({
    queryKey: ['manager', managerId, branchId, 'feedback', serviceId],
    queryFn: () => getServiceFeedback({ data: { branchId, serviceId: serviceId ?? '' } }),
    enabled: !!serviceId,
    retry: false,
  })
  const data = feedback.data

  return (
    <section aria-labelledby="service-feedback-heading" className="space-y-4 border-t pt-6">
      <h2 id="service-feedback-heading" className="text-xl font-semibold">
        Service feedback
      </h2>
      {serviceId ? (
        <>
          <label
            className="grid max-w-sm gap-1 text-sm font-medium"
            htmlFor="manager-feedback-service"
          >
            Feedback service
            <Select value={serviceId} onValueChange={setSelectedId}>
              <SelectTrigger id="manager-feedback-service">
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
          {feedback.isPending ? <LoadingMessage>Loading service feedback…</LoadingMessage> : null}
          {feedback.isError ? (
            <div className="space-y-2">
              <FeedbackMessage kind="error">
                {data
                  ? 'Could not refresh. Showing the last loaded feedback.'
                  : feedback.error.message}
              </FeedbackMessage>
              <Button
                variant="outline"
                disabled={feedback.isFetching}
                onClick={() => void feedback.refetch()}
              >
                Retry feedback
              </Button>
            </div>
          ) : null}
          {data && data.responseCount === 0 ? (
            <p className="text-sm text-muted-foreground">
              There is no feedback for this service yet.
            </p>
          ) : null}
          {data && data.responseCount > 0 ? (
            <>
              <dl className="grid grid-cols-2 gap-4 border-y py-4">
                <div>
                  <dt className="text-sm text-muted-foreground">Average rating</dt>
                  <dd className="text-xl font-semibold tabular-nums">
                    {data.averageRating?.toFixed(1)} / 5
                  </dd>
                </div>
                <div>
                  <dt className="text-sm text-muted-foreground">Responses</dt>
                  <dd className="text-xl font-semibold tabular-nums">{data.responseCount}</dd>
                </div>
              </dl>
              <h3 className="font-medium">Recent comments</h3>
              {data.recentComments.length ? (
                <ul className="divide-y">
                  {data.recentComments.map((comment, index) => (
                    // The private read model provides text only, and duplicate comments are valid.
                    // biome-ignore lint/suspicious/noArrayIndexKey: comments have no row identifiers
                    <li className="whitespace-pre-wrap break-words py-3 text-sm" key={index}>
                      {comment}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-sm text-muted-foreground">No written comments yet.</p>
              )}
            </>
          ) : null}
        </>
      ) : (
        <p className="text-sm text-muted-foreground">Add a service to view feedback.</p>
      )}
    </section>
  )
}
