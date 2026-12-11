import { useEffect, useState } from 'react'

export function validateSupportingDocuments(files: File[]) {
  if (!files.length) return 'Attach at least one supporting document to join this service.'
  if (
    files.length > 5 ||
    files.some(
      (file) =>
        !/\.(pdf|png|jpe?g)$/i.test(file.name) || file.size < 1 || file.size > 10 * 1024 * 1024,
    )
  ) {
    return 'Choose up to five PDF, PNG, or JPG files of at most 10 MiB each.'
  }
}

export function SupportingDocumentPicker({
  guidance,
  disabled,
}: {
  guidance: string
  disabled: boolean
}) {
  const [files, setFiles] = useState<File[]>([])
  return (
    <fieldset className="space-y-2 rounded-lg border p-4" disabled={disabled}>
      <legend className="px-1 font-semibold">Supporting documents</legend>
      <p id="document-guidance" className="text-sm text-muted-foreground">
        {guidance}
      </p>
      <label className="block text-sm font-medium" htmlFor="supporting-documents">
        Choose supporting documents
      </label>
      <input
        id="supporting-documents"
        className="block max-w-full text-sm"
        type="file"
        name="documents"
        multiple
        accept=".pdf,.png,.jpg,.jpeg"
        aria-describedby="document-guidance document-limits"
        onChange={(event) => setFiles(Array.from(event.currentTarget.files ?? []))}
      />
      <p id="document-limits" className="text-sm text-muted-foreground">
        Required. Up to five PDF, PNG, or JPG files, 10 MiB each.
      </p>
      {files.length > 0 && !validateSupportingDocuments(files) ? (
        <ul className="flex flex-wrap gap-4">
          {files.map((file) => (
            <SelectedDocument key={`${file.name}-${file.size}-${file.lastModified}`} file={file} />
          ))}
        </ul>
      ) : null}
    </fieldset>
  )
}

function SelectedDocument({ file }: { file: File }) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    if (!/\.(png|jpe?g)$/i.test(file.name)) return
    const preview = URL.createObjectURL(file)
    setUrl(preview)
    return () => URL.revokeObjectURL(preview)
  }, [file])

  return (
    <li className="max-w-full space-y-1 text-sm">
      {url ? (
        <img
          src={url}
          alt={`Preview of ${file.name}`}
          className="max-h-32 max-w-48 rounded border object-contain"
        />
      ) : null}
      <p className="break-all">{file.name}</p>
    </li>
  )
}
