import { useQuery } from '@tanstack/react-query'
import { ticketDocumentsOptions } from '@/lib/ticket-documents'
import { FeedbackMessage } from './feedback-message'
import { Button } from './ui/button'

export function TicketDocuments({ userId, ticketId }: { userId: string; ticketId: string }) {
  const documents = useQuery(ticketDocumentsOptions(userId, ticketId))
  if (documents.isError) {
    return (
      <div className="space-y-2">
        <FeedbackMessage kind="error">{documents.error.message}</FeedbackMessage>
        <Button variant="outline" onClick={() => void documents.refetch()}>
          Retry loading documents
        </Button>
      </div>
    )
  }
  if (!documents.data?.length) return null
  return (
    <section aria-label="Supporting documents" className="space-y-3 rounded-lg border p-4">
      <h3 className="font-semibold">Supporting documents</h3>
      <ul className="flex flex-wrap gap-4">
        {documents.data.map(({ id, fileName, mediaType }) => {
          const url = `/api/tickets/${encodeURIComponent(ticketId)}/documents/${encodeURIComponent(id)}`
          return (
            <li key={id} className="max-w-full space-y-1 text-sm">
              {mediaType.startsWith('image/') ? (
                <img
                  src={url}
                  alt={`Uploaded ${fileName}`}
                  className="max-h-32 max-w-48 rounded border object-contain"
                />
              ) : null}
              <a className="inline-block break-all underline" href={url} download={fileName}>
                Download {fileName}
              </a>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
