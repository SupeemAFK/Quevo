import { FileUp, X } from 'lucide-react'
import { type RefObject, useEffect, useRef, useState } from 'react'
import { Button } from './ui/button'

const maxDocumentBytes = 10 * 1024 * 1024
const maxTotalDocumentBytes = 30 * 1024 * 1024

export function validateSupportingDocuments(files: File[]) {
  if (!files.length) return 'Attach at least one supporting document to join this service.'
  if (
    files.length > 5 ||
    files.some(
      (file) =>
        !/\.(pdf|png|jpe?g)$/i.test(file.name) || file.size < 1 || file.size > maxDocumentBytes,
    )
  ) {
    return 'Choose up to five PDF, PNG, or JPG files of at most 10 MiB each.'
  }
  if (files.reduce((total, file) => total + file.size, 0) > maxTotalDocumentBytes) {
    return 'Supporting documents must total 30 MiB or less.'
  }
}

export function SupportingDocumentPicker({
  guidance,
  disabled,
  buttonRef,
}: {
  guidance: string
  disabled: boolean
  buttonRef: RefObject<HTMLButtonElement | null>
}) {
  const [files, setFiles] = useState<Array<{ id: number; file: File }>>([])
  const inputRef = useRef<HTMLInputElement>(null)
  const nextFileID = useRef(0)

  function removeFile(id: number) {
    const nextFiles = files.filter((selected) => selected.id !== id)
    const transfer = new DataTransfer()
    for (const selected of nextFiles) transfer.items.add(selected.file)
    if (inputRef.current) inputRef.current.files = transfer.files
    setFiles(nextFiles)
  }

  return (
    <fieldset className="space-y-2 rounded-lg border p-4" disabled={disabled}>
      <legend className="px-1 font-semibold">Supporting documents</legend>
      <p id="document-guidance" className="text-sm text-muted-foreground">
        {guidance}
      </p>
      <label className="text-sm font-medium" htmlFor="supporting-documents">
        Choose supporting documents
      </label>
      <input
        id="supporting-documents"
        ref={inputRef}
        className="sr-only"
        type="file"
        name="documents"
        multiple
        accept=".pdf,.png,.jpg,.jpeg"
        aria-describedby="document-guidance document-limits"
        tabIndex={-1}
        onChange={(event) =>
          setFiles(
            Array.from(event.currentTarget.files ?? []).map((file) => ({
              id: nextFileID.current++,
              file,
            })),
          )
        }
      />
      <Button
        ref={buttonRef}
        className="min-h-10"
        disabled={disabled}
        onClick={() => inputRef.current?.click()}
        type="button"
        variant="outline"
        aria-describedby="document-guidance document-limits"
      >
        <FileUp aria-hidden="true" size={16} />
        Choose files
      </Button>
      <span aria-live="polite" className="ml-3 text-sm text-muted-foreground">
        {files.length
          ? `${files.length} file${files.length === 1 ? '' : 's'} selected`
          : 'No files selected'}
      </span>
      <p id="document-limits" className="text-sm text-muted-foreground">
        Required. Up to five PDF, PNG, or JPG files, 10 MiB each and 30 MiB total.
      </p>
      {files.length > 0 ? (
        <ul className="flex flex-wrap gap-4">
          {files.map(({ id, file }) => (
            <SelectedDocument key={id} file={file} onRemove={() => removeFile(id)} />
          ))}
        </ul>
      ) : null}
    </fieldset>
  )
}

function SelectedDocument({ file, onRemove }: { file: File; onRemove: () => void }) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    if (!/\.(png|jpe?g)$/i.test(file.name)) return
    const preview = URL.createObjectURL(file)
    setUrl(preview)
    return () => URL.revokeObjectURL(preview)
  }, [file])

  return (
    <li className="flex max-w-full items-start gap-2 rounded-md border p-2 text-sm">
      <div className="min-w-0 space-y-1">
        {url ? (
          <img
            src={url}
            alt={`Preview of ${file.name}`}
            className="max-h-32 max-w-48 rounded border object-contain"
          />
        ) : null}
        <p className="break-all">{file.name}</p>
      </div>
      <Button
        aria-label={`Remove ${file.name}`}
        className="shrink-0"
        onClick={onRemove}
        size="icon-sm"
        type="button"
        variant="ghost"
      >
        <X aria-hidden="true" size={16} />
      </Button>
    </li>
  )
}
