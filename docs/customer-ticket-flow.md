# Customer ticket flow

Customers see their active tickets first. A customer with any active ticket cannot start another join in any branch, service, or queue; the page keeps links to existing tickets and explains that joining is available again after all active tickets reach a terminal state. When no active ticket exists, one available service is shown as context and the join action is ready without a redundant selection. With multiple services, customers choose using native, keyboard-operable radio controls.

Service choices use a clear bordered selected state with service and branch icons. Active-ticket rows enter and reorder with short layout transitions. The ticket view gives the number and status the strongest hierarchy, pairs status labels with recognizable icons, and uses the branch and business date as supporting details.

A queue can temporarily pause new joins. Paused queues show the reason when one is available, and customers can choose another queue. Existing tickets continue through the normal flow.

Queue joining remains a typed server-function request to the existing API. The UI disables the action while the request is pending, redirects to the assigned ticket after success, and shows an API conflict if another browser or concurrent request already created an active ticket. The API serializes joins by customer and checks active tickets across all branches, services, queues, and dates before allocating a number. The active-ticket query is refreshed when the customer revisits the join page so terminal tickets are not treated as active indefinitely.

The optional demo catalog requires supporting documents for Account Opening and Personal Loan Application. Customers can select up to five PDF, PNG, or JPG files of up to 10 MiB each and 30 MiB total and preview selected images before joining. New file bytes are stored in a private Cloud Storage bucket; the ticket and document metadata are committed in PostgreSQL. If ticket creation fails after upload, Quevo removes the new objects so the customer can retry with their selections. Existing database-stored documents remain readable. Use synthetic documents in the demo catalog.

Customers can preview or download their files from the ticket page. The assigned operator can view them while handling the ticket. Files are also available through the API to managers of the ticket's branch.

## Ticket status

The ticket page gives the number and current status first, then displays the service, branch, and business date. It provides concise guidance for every backend state:

| API state | Guidance |
| --- | --- |
| `WAITING` | Keep the page open or check back for updates. |
| `PENDING` | It is the customer's turn; go to the service desk. |
| `OPERATING` | Service is in progress; stay with the operator. |
| `COMPLETED` | Service is complete. |
| `SKIPPED` | Ask the service desk for guidance. |
| `CANCELLED` | The customer cancelled and can join again if they still need service. |
| `NO_SHOW` | The service team marked the ticket as no-show. The customer can join again if they still need service. |

While a ticket is `WAITING`, the customer can choose **Leave queue**. A confirmation dialog names the ticket and explains that the place in line will be lost; **Cancel ticket** confirms and **Keep waiting** dismisses the dialog. Cancellation is a typed server request to `POST /tickets/{ticketId}/cancel`. The API scopes the ticket to the signed-in owner, accepts only a `WAITING` ticket, and persists `CANCELLED` with its cancellation time. A ticket owned by another customer is reported as not found, and a called or terminal ticket is rejected with a conflict. After success the page shows the `CANCELLED` state and the customer can join the same service again; the cancelled ticket number is not reused.

The ticket page checks the API for status updates every 10 seconds while the page is visible and online. Polling pauses when the page is hidden or offline and resumes when it is visible and connected again. Customers can also choose **Refresh status**. If a refresh fails, the page keeps the last successful ticket status visible, shows an error, and offers the same refresh button for retry.

Button feedback, the ticket number, and status icon use short transitions. The text state is available immediately and remains visible with reduced motion. The ticket displays the persisted status. Waiting tickets show their position within their queue and business date. Estimated wait uses recent service times for tickets from the current branch business date and is unavailable until there have been five qualifying completions. For an earlier ticket, the page still shows the original business date and its queue position, with guidance to speak to the service desk.

When the page detects a called ticket, it announces the call once in that tab. Customers can turn on sound or request browser notification permission from the ticket page. In-page call alerts remain available when browser notifications are unsupported or denied.

Customers can rate a completed visit once while its feedback window is open. The service manager sees the aggregate rating and recent comments without customer identifiers.

## Validation

- Component tests cover one-service auto-selection, multiple-service choice, duplicate prevention, join errors, active-ticket recovery, all ticket-state guidance, cancellation confirmation and errors, manual refresh, and reduced-motion-safe status transitions.
- Refresh tests cover the 10-second setting, pausing and resuming polling, preserving the last successful status after failure, and retrying manually.
- The `customer-queue.spec.ts` Playwright flow covers joining, recovering an active ticket, manual refresh, cancellation and rejoin, and duplicate-request conflicts. It also checks that an open ticket page shows Called, In service, Completed, and No-show after operator actions without a manual refresh.
- The `ticket-documents.spec.ts` Playwright flow covers the required-file check, rejection of invalid files, local previews, and private document access after ticket reload for both banking services.
- The Playwright flow requires the repository's Docker-backed E2E setup; see the [development guide](development.md#end-to-end-tests).
