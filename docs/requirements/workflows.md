# User Journeys and Ticket Lifecycle

**Status:** Customer service selection, queue joining, active-ticket recovery, own-ticket status, and the seeded operator queue workflow are implemented. Operator history, real-time updates, and detailed later-sprint policies remain outside the current feature scope.
**Sources:** group_work_specs_v1.pdf §6 Theme 9 and the user-provided diagrams.

A queue is the shared line for a branch service. A ticket is one customer's entry in that queue; it carries the lifecycle state. The diagram shows the implemented customer and operator ticket-processing journey. The separate completed/skipped history view in the supplied dashboard diagram is deferred from this feature.

## Customer and operator journey

```mermaid
flowchart TB
  subgraph Customer
    direction LR
    C1[Authenticate] --> C2[Select a branch service] --> C3[Join service queue] --> C4[Receive WAITING ticket] --> C5[View own ticket status]
    C5 -->|lose URL or sign in on another device| C6[Find active ticket]
  end

  subgraph Operator
    direction LR
    O1[Authenticate] --> O2[Operator dashboard]
    O2 --> OV[Overview: authorized queues]
    O2 --> OW[Queue tickets: WAITING]
    OW --> CALL[Call next ticket]
    CALL --> NOTIFY[Notify customer<br/>actor and channel TBD]
    NOTIFY --> START[Start when customer arrives]
    NOTIFY --> SKIP[Skip while PENDING]
    START --> FINISH[Complete service]
  end

  DB[(PostgreSQL)]
  C3 -->|create ticket as WAITING| DB
  C5 -->|read own ticket| DB
  C6 -->|list active tickets owned by customer| DB
  O2 -->|read authorized queues| DB
  OW -->|read waiting tickets| DB
  CALL -->|atomically assign and set PENDING| DB
  START -->|set OPERATING| DB
  FINISH -->|set COMPLETED| DB
  SKIP -->|set SKIPPED| DB
```

The current operator view covers authorized queues, waiting tickets, and the operator's current ticket. A separate completed/skipped history report is outside this feature. Customer notification is a workflow step; whether it is a staff action or automated delivery, and the delivery channel, have not been decided.

### Ticket lifecycle

```mermaid
stateDiagram-v2
  [*] --> WAITING: Customer joins the service queue
  WAITING --> PENDING: Operator calls next; assign operator atomically
  PENDING --> OPERATING: Assigned operator starts service
  OPERATING --> COMPLETED: Assigned operator finishes service
  PENDING --> SKIPPED: Assigned operator skips ticket
  WAITING --> CANCELLED: Owner cancels their waiting ticket
  COMPLETED --> [*]
  SKIPPED --> [*]
  CANCELLED --> [*]
```

A ticket can be skipped only while PENDING. COMPLETED, SKIPPED, and CANCELLED are terminal. The accepted cancellation policy allows the authenticated owner to cancel only a WAITING ticket atomically; a called or terminal ticket is rejected, another customer's ticket is reported as not found, the cancelled number is not reused, and the customer may join the service again. The no-show policy is approved in D-017/BR-014: the assigned operator on an authorized queue moves a PENDING ticket to terminal NO_SHOW, with no automatic timeout, no customer notification, no reassignment, no ticket-number reuse, and customer rejoin allowed; ticket_events records the audit.

## Interpretation and open decisions

- The operator dashboard has an overview of authorized queues, a WAITING ticket view, and the operator's current ticket. A completed/skipped history view remains deferred.
- A successful Call next action atomically assigns the WAITING ticket to the operator and changes it to PENDING.
- The journey includes notifying the customer after a call. The diagrams leave the actor and delivery channel open; they do not imply SMS, push, or another integration.
- This diagram shows the Sprint 1 slice plus the implemented Sprint 2 owner cancellation and operator no-show. The official Theme 9 brief puts multiple queues/counters, priority policy if applicable, and service summaries in later sprints. The no-show transition and rejoin rules are approved in D-017/BR-014.
- FIFO orders tickets by joined time and immutable ticket ID; only the assigned operator performs operator transitions, including no-show, and only the owner may cancel a WAITING ticket.

## Lab 7 assignment-change overlay

This section amends the Sprint 1 assignment rule under change request CR-L7-01; it does not rewrite the accepted Sprint 1 baseline above. The current assignee may transfer a `PENDING` or `OPERATING` ticket to another operator authorized for the same service when that operator has no active ticket. A successful transfer changes assignment and appends an audit record atomically. Ticket state and lifecycle timestamps stay unchanged. Afterward, only the new assignee may start, complete, or skip according to the existing state rules. `WAITING`, `COMPLETED`, and `SKIPPED` tickets cannot be transferred.
