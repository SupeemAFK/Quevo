# Operator queue dashboard

The operator workspace puts the current ticket and next action first, with the ordered waiting list beside it on wide screens and directly below it on mobile. Service and branch context stays visible. Operators with one authorized queue do not see a redundant selector; operators with multiple queues can switch with a compact mobile select or the desktop service navigation.

Lucide icons distinguish service context, refresh, call, start, skip, and completion actions. Waiting counts and ticket/status changes use short transitions so the queue feels responsive without delaying an action.

## Backend-owned lifecycle

The UI follows the existing API transitions and does not optimistically change ticket state:

- With waiting customers and no current ticket, **Call next** claims the oldest waiting ticket.
- A called (`PENDING`) ticket can be started, skipped, or marked no-show.
- An in-service (`OPERATING`) ticket can be completed.
- An empty queue shows a short message and a refresh control; it does not show a disabled call action.

Queue actions are disabled while a command is pending. After the API confirms a call, start, complete, skip, or no-show, the affected queue updates immediately from the response and the dashboard refreshes queue data in the background. The UI announces the outcome. The API provides the waiting order and count.

The dashboard checks the API for assigned queues and the selected queue every 10 seconds while the page is visible and online. Polling pauses when the page is hidden or offline and resumes when it is visible and connected again. When a refresh fails, the dashboard keeps the last successful queue data visible, shows an error, and offers **Refresh queue** for manual retry.

## Validation

- `OperatorQueue` component tests cover current-ticket actions, status text, waiting order and positions, empty queues, pending controls, focus after a confirmed transition, and state retention after failure.
- Refresh and queue-state tests cover the polling interval, pause and resume, failure and retry, and the immediate application of API-confirmed ticket changes.
- The `customer-queue.spec.ts` Playwright flow exercises call, start, complete, skip, no-show, manual refresh, role guards, keyboard focus, and the narrow-screen operator workspace.
- The browser test requires the Docker-backed E2E setup; see the [development guide](development.md#end-to-end-tests).
