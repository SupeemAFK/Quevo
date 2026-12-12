import type { components } from '@/client/api/schema'

export function ServiceRequestAnswers({
  answers,
}: {
  answers?: components['schemas']['queue.ServiceRequestAnswer'][]
}) {
  if (!answers?.length) return null

  return (
    <section className="mt-4 space-y-2 border-t pt-4">
      <h2 className="font-semibold">Request answers</h2>
      <dl className="space-y-2 break-words text-sm">
        {answers.map(({ label, value }) => (
          <div key={label}>
            <dt className="font-medium text-muted-foreground">{label}</dt>
            <dd className="whitespace-pre-wrap">{value}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
